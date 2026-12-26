package domain

import "syscall"

func Home() string {
	home, _ := syscall.Getenv("HOME")
	return home
}
