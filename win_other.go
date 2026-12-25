//go:build !windows

package main

import "os/exec"

func hideWindow(c *exec.Cmd) {}

func runNativeWindow(url string) bool { return false }
func focusNative()                    {}
func allowForeground()                {}
