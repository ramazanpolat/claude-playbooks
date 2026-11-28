package cmd

import (
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// stagingDirs are the temporary folders stageSource made and has not yet
// removed: what an interrupted update removes before it exits.
var stagingDirs = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

func holdStaging(dir string) {
	stagingDirs.Lock()
	stagingDirs.m[dir] = true
	stagingDirs.Unlock()
}

func releaseStaging(dir string) {
	stagingDirs.Lock()
	delete(stagingDirs.m, dir)
	stagingDirs.Unlock()
}

// signalExit ends the process after an interrupt; a variable for tests.
var signalExit = os.Exit

// removeStagingOnSignal makes Ctrl-C (SIGINT) and SIGTERM remove the
// staging folders and exit 128 plus the signal's number, until the
// returned stop runs; stop restores the default handling. It is armed while
// an update changes nothing yet: a signal that arrived before stop returns
// is acted on before stop returns, so nothing runs after it.
func removeStagingOnSignal() (stop func()) {
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	quit := make(chan struct{})
	done := make(chan struct{})
	act := func(s os.Signal) {
		stagingDirs.Lock()
		for dir := range stagingDirs.m {
			os.RemoveAll(dir)
			delete(stagingDirs.m, dir)
		}
		stagingDirs.Unlock()
		fmt.Fprintln(os.Stderr, "Interrupted: the staged source was removed; nothing was changed.")
		code := 1
		if n, ok := s.(syscall.Signal); ok {
			code = 128 + int(n)
		}
		signalExit(code)
	}
	go func() {
		defer close(done)
		defer signal.Stop(sigs)
		select {
		case s := <-sigs:
			act(s)
		case <-quit:
			signal.Stop(sigs)
			select {
			case s := <-sigs:
				act(s)
			default:
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(quit)
			<-done
		})
	}
}
