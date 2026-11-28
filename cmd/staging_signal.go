package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// stagingDirs are the temporary folders stageSource made and has not yet
// removed, and the programs writing into them (a git clone): what an
// interrupted update stops and removes before it exits.
var stagingDirs = struct {
	sync.Mutex
	m        map[string]bool
	children map[*stagingChild]bool
}{m: map[string]bool{}, children: map[*stagingChild]bool{}}

// stagingChild is a program writing into a staging folder; done closes when
// it has exited and been waited for.
type stagingChild struct {
	p    *os.Process
	done chan struct{}
}

// stagingWrite is held for reading by each entry a copy writes; an interrupt
// takes it for writing and keeps it, so no copy writes again once it has
// removed the staging folders.
var stagingWrite sync.RWMutex

// runStagingChild runs c, a program writing into a staging folder, as Run
// does, where an interrupt can stop it before it removes the folder.
func runStagingChild(c *exec.Cmd) error {
	if err := c.Start(); err != nil {
		return err
	}
	ch := &stagingChild{p: c.Process, done: make(chan struct{})}
	stagingDirs.Lock()
	stagingDirs.children[ch] = true
	stagingDirs.Unlock()
	err := c.Wait()
	close(ch.done)
	stagingDirs.Lock()
	delete(stagingDirs.children, ch)
	stagingDirs.Unlock()
	return err
}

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
		// Writers first: no copy writes once this holds stagingWrite, and
		// a program writing into a staging folder is killed and waited for
		// (a few seconds at most), so nothing recreates what is removed.
		stagingWrite.Lock()
		defer stagingWrite.Unlock() // reached only where signalExit returns: tests
		stagingDirs.Lock()
		for ch := range stagingDirs.children {
			ch.p.Kill()
			select {
			case <-ch.done:
			case <-time.After(5 * time.Second):
			}
		}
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
