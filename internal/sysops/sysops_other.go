//go:build !windows

package sysops

import "context"

func RecycleBinSize() (int64, error)                    { return 0, ErrUnsupported }
func EmptyRecycleBin() error                            { return ErrUnsupported }
func StopService(context.Context, string) (bool, error) { return false, ErrUnsupported }
func StartService(string) error                         { return ErrUnsupported }
