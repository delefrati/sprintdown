package main

import "syscall"

// detachedProcess is DETACHED_PROCESS: no console to go away with.
const detachedProcess = 0x00000008

// detached starts a process with no console of its own, so it outlives this one.
func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP}
}
