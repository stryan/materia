package lock

import (
	"context"
	"errors"
	"time"

	"github.com/gofrs/flock"
)

type FileLock struct {
	timeout int
	inner   *flock.Flock
}

func (f *FileLock) Lock() error {
	ok, err := f.inner.TryLock()
	if ok {
		return nil
	}
	if !ok {
		return ErrLockInUse
	}
	return err
}

func (f *FileLock) LockOrWait(ctx context.Context) error {
	if f.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeoutCause(ctx, time.Duration(f.timeout)*time.Second, ErrLockTimeout)
		defer cancel()
	}
	if _, err := f.inner.TryLockContext(ctx, 50*time.Millisecond); err != nil {
		if errors.Is(context.Cause(ctx), ErrLockTimeout) {
			return ErrLockTimeout
		}
		return err
	}
	return nil
}

func (f *FileLock) Unlock() error {
	return f.inner.Unlock()
}

func (f *FileLock) Close() error {
	return f.inner.Close()
}

func NewFileLock(path string, timeout int) (*FileLock, error) {
	return &FileLock{
		timeout: timeout,
		inner:   flock.New(path),
	}, nil
}
