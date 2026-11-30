package lock

import "errors"

var (
	ErrLockInUse   = errors.New("lock in use")
	ErrLockTimeout = errors.New("timeout getting lock")
)
