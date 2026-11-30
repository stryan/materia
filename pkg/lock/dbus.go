package lock

import (
	"context"
	"errors"
	"fmt"
	"os/user"
	"time"

	"charm.land/log/v2"
	"github.com/godbus/dbus/v5"
)

const MateriaBusName = "systems.primamateria.materia"

type DbusLock struct {
	conn    *dbus.Conn
	locked  bool
	timeout int
}

func NewDbusLocker(path string, timeout int) (*DbusLock, error) {
	currentUser, err := user.Current()
	if err != nil {
		return nil, err
	}
	isRoot := currentUser.Username == "root"
	l := &DbusLock{
		timeout: timeout,
	}
	if path == "" {
		if isRoot {
			l.conn, err = dbus.ConnectSystemBus()
			if err != nil {
				return nil, err
			}
		} else {
			l.conn, err = dbus.ConnectSessionBus()
			if err != nil {
				return nil, err
			}
		}
	} else {
		conn, err := dbus.Connect("unix:path=" + path)
		if err != nil {
			return nil, err
		}
		l.conn = conn
	}

	return l, nil
}

func (l *DbusLock) Lock() error {
	if l.locked {
		return nil
	}
	reply, err := l.conn.RequestName(MateriaBusName, dbus.NameFlagDoNotQueue)
	if err != nil {
		return err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return ErrLockInUse
	}
	l.locked = true
	return nil
}

func (l *DbusLock) LockOrWait(ctx context.Context) error {
	if l.locked {
		return nil
	}

	signals := make(chan *dbus.Signal, 10)
	l.conn.Signal(signals)
	defer func() {
		l.conn.RemoveSignal(signals)
	}()

	reply, err := l.conn.RequestName(MateriaBusName, 0)
	if err != nil {
		return err
	}
	switch reply {
	case dbus.RequestNameReplyPrimaryOwner:
		l.locked = true
		return nil
	case dbus.RequestNameReplyInQueue:
		log.Infof("waiting for materia lock: %v", MateriaBusName)
	default:
		return fmt.Errorf("unexpected dbus response when locking: %v", reply)
	}
	lctx, cancelFunc := context.WithTimeoutCause(ctx, time.Duration(l.timeout)*time.Second, ErrLockTimeout)
	defer cancelFunc()
	for {
		select {
		case <-lctx.Done():
			_, err := l.conn.ReleaseName(MateriaBusName) // otherwise dbus will still give us the name
			if err != nil {
				log.Warnf("failed to release queued name on cancel: %v", err)
			}
			return ctx.Err()
		case sig, ok := <-signals:
			if !ok {
				return errors.New("dbus lock signal channel closed during read")
			}
			if sig.Name != "org.freedesktop.DBus.NameAcquired" || len(sig.Body) == 0 {
				continue
			}
			if name, ok := sig.Body[0].(string); ok && name == MateriaBusName {
				log.Info("acquired materia lock")
				l.locked = true
				return nil
			}
		}
	}
}

func (l *DbusLock) Unlock() error {
	if !l.locked {
		return nil
	}
	reply, err := l.conn.ReleaseName(MateriaBusName)
	if err != nil {
		return err
	}
	switch reply {
	case dbus.ReleaseNameReplyReleased:
		l.locked = false
		return nil
	case dbus.ReleaseNameReplyNotOwner:
		l.locked = false
		return fmt.Errorf("attempted to unlock %s but not owner", MateriaBusName)
	case dbus.ReleaseNameReplyNonExistent:
		l.locked = false
		return fmt.Errorf("attempted to unlock %s, lock does not exist", MateriaBusName)
	default:
		return fmt.Errorf("error unlocking %s: %v", MateriaBusName, reply)
	}
}

func (l *DbusLock) Close() error {
	// auto releases names
	l.locked = false
	return l.conn.Close()
}
