package executor

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"charm.land/log/v2"
	"primamateria.systems/materia/pkg/actions"
	"primamateria.systems/materia/pkg/components"
	"primamateria.systems/materia/pkg/plan"
	"primamateria.systems/materia/pkg/services"
)

type FinalStateUnhealthyError struct {
	Expected services.ServicesSlice
	Actual   services.ServicesSlice
}

func (e *FinalStateUnhealthyError) Error() string {
	return fmt.Sprintf("Execute in unhealthy state: Expected %v, Actual%v", e.Expected, e.Actual)
}

type serviceComparison struct {
	service  string
	expected services.ServiceState
	timeout  int
}

type Executor struct {
	ExecutorConfig
	host           Host
	defaultTimeout int
}

func NewExecutor(conf ExecutorConfig, host Host, timeout int) *Executor {
	return &Executor{
		conf,
		host,
		timeout,
	}
}

func (e *Executor) Execute(ctx context.Context, plan *plan.Plan) (int, error) {
	if plan.Empty() {
		return -1, nil
	}
	lastAction := make(map[string]actions.Action)
	expectedServices := make(services.ServicesSlice)
	steps := 0
	// Execute actions
	for _, v := range plan.Steps() {
		if e.Verbose {
			log.Infof("%v. %v", steps+1, v.Pretty())
		}
		err := e.executeAction(ctx, v)
		if err != nil {
			return steps, err
		}

		if v.Todo.IsServiceAction() && v.Target.Kind != components.ResourceTypeHost {
			if endState, ok := v.GetServiceUntilState(); ok {
				// we know exact what state it should be in, don't bother guessing
				expectedServices[v.Target.Service()] = services.ServiceState(endState)
				continue
			}
			lastAction[v.Target.Service()] = v
		}
		steps++
	}

	// verify services are in their expected end state (i.e. the result of the last service change command)
	serviceDiffs := make([]serviceComparison, 0, len(expectedServices))
	for k, v := range lastAction {
		serv, err := e.host.GetService(ctx, k)
		if err != nil {
			if errors.Is(err, services.ErrServiceNotFound) && v.Todo == actions.ActionStop {
				// nothing to do if the service is fully gone
				continue
			}
			return steps, fmt.Errorf("unable to get service %v for final check: %w", k, err)
		}

		finalState := services.StateUnknown
		timeout := e.defaultTimeout
		if dynamicTimeout, ok := v.GetServiceTimeout(); ok {
			timeout = dynamicTimeout
		}
		switch v.Todo {
		case actions.ActionRestart, actions.ActionStart, actions.ActionReload:
			finalState = services.StateActive
		case actions.ActionStop:
			finalState = services.StateInactive
		case actions.ActionEnable, actions.ActionDisable:
		default:
			return steps, fmt.Errorf("unknown service action state: %v", v)
		}
		if finalState != services.StateUnknown && finalState != services.StateInternalWildcard {
			expectedServices[serv.Name] = finalState
			serviceDiffs = append(serviceDiffs, serviceComparison{
				service:  serv.Name,
				expected: finalState,
				timeout:  timeout,
			})
		}
	}
	finalState := struct {
		finalServices services.ServicesSlice
		badState      bool
		mu            sync.RWMutex
	}{
		finalServices: make(services.ServicesSlice),
		badState:      false,
	}
	var servWG sync.WaitGroup
	for _, v := range serviceDiffs {
		serv := v.service
		state := v.expected
		servWG.Add(1)
		go func(serv string, state services.ServiceState) {
			defer servWG.Done()
			err := e.host.WaitUntilState(ctx, serv, state, v.timeout)
			if err == nil {
				finalState.mu.Lock()
				finalState.finalServices[serv] = state
				finalState.mu.Unlock()
				return
			}
			if !errors.Is(err, services.ErrOperationTimedOut) {
				log.Warnf("Error waiting for final service %v check: %v", serv, err)
			}
			finalState.mu.Lock()
			finalState.badState = true
			finalState.mu.Unlock()
			fserv, err := e.host.GetService(ctx, serv)
			if err != nil {
				if errors.Is(err, services.ErrServiceNotFound) && state == services.StateInactive {
					// nothing to do if the service is fully gone
					return
				}
				finalState.mu.Lock()
				finalState.finalServices[serv] = services.StateUnknown
				finalState.mu.Unlock()
				return
			}

			finalState.mu.Lock()
			finalState.finalServices[serv] = fserv.State
			finalState.mu.Unlock()
		}(serv, state)
	}
	servWG.Wait()
	if finalState.badState {
		return steps, &FinalStateUnhealthyError{
			Expected: expectedServices,
			Actual:   finalState.finalServices,
		}
	}
	return steps, nil
}

func (e *Executor) executeAction(ctx context.Context, v actions.Action) error {
	handlers, ok := handlerList[v.Target.Kind]
	if !ok {
		return fmt.Errorf("unsupported resource type: %v for target %v", v.Target.Kind, v.Target)
	}

	handler, ok := handlers[v.Todo]
	if !ok {
		return fmt.Errorf("no %v handler registered for action type %v", v.Target.Kind, v.Todo)
	}
	return handler(ctx, e, v)
}
