// Copyright (c) 2026, WSO2 LLC. (http://www.wso2.com).
//
// WSO2 LLC. licenses this file to you under the Apache License,
// Version 2.0 (the "License"); you may not use this file except
// in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

// Package debugger holds the debugger state: breakpoints and the strands
// stopped at them. It implements exec.DebugHook and does no I/O.
package debugger

import (
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/ballerina-nutcracker/ballerina/bir"
)

type EventKind int

const (
	// EventStopped is sent when a strand stops at a breakpoint.
	EventStopped EventKind = iota
	// EventContinued is sent when the stopped strands are resumed.
	EventContinued
)

// StopEvent describes where a strand stopped. Line is 1-based.
type StopEvent struct {
	StrandID uint64
	File     string
	Line     int
	Function string
}

type Event struct {
	Kind EventKind
	// Stop is set only for EventStopped.
	Stop StopEvent
}

// breakpoint is keyed by the base file name and the 1-based line.
type breakpoint struct {
	file string
	line int
}

// Controller stops only the strand that hits a breakpoint. Continue resumes
// every stopped strand at once by closing the shared resume channel.
type Controller struct {
	enabled atomic.Bool

	mu          sync.RWMutex
	breakpoints map[breakpoint]struct{}
	resume      chan struct{}
	listener    func(Event)
}

func New() *Controller {
	c := &Controller{
		breakpoints: make(map[breakpoint]struct{}),
		resume:      make(chan struct{}),
	}
	c.enabled.Store(true)
	return c
}

// SetListener sets the function that receives debugger events. It is called
// on the strand's goroutine, so it must not block.
func (c *Controller) SetListener(l func(Event)) {
	c.mu.Lock()
	c.listener = l
	c.mu.Unlock()
}

// AddBreakpoint adds a breakpoint at a 1-based line. Only the base name of
// file is used.
func (c *Controller) AddBreakpoint(file string, line int) {
	c.mu.Lock()
	c.breakpoints[breakpoint{file: filepath.Base(file), line: line}] = struct{}{}
	c.mu.Unlock()
}

// ShouldStop implements exec.DebugHook. BIR lines are 0-based.
func (c *Controller) ShouldStop(loc *bir.Location) bool {
	if !c.enabled.Load() {
		return false
	}
	key := breakpoint{file: filepath.Base(loc.FilePath()), line: loc.StartLine() + 1}
	c.mu.RLock()
	_, ok := c.breakpoints[key]
	c.mu.RUnlock()
	return ok
}

// Stop implements exec.DebugHook. It blocks the calling strand until
// Continue or Detach is called.
func (c *Controller) Stop(strandID uint64, functionKey string, loc bir.Location) {
	// Take the channel before emitting the event, so a Continue that arrives
	// right after the event still releases this strand.
	c.mu.RLock()
	if !c.enabled.Load() {
		c.mu.RUnlock()
		return
	}
	resume := c.resume
	listener := c.listener
	c.mu.RUnlock()

	if listener != nil {
		listener(Event{
			Kind: EventStopped,
			Stop: StopEvent{
				StrandID: strandID,
				File:     filepath.Base(loc.FilePath()),
				Line:     loc.StartLine() + 1,
				Function: functionKey,
			},
		})
	}
	<-resume
}

// Continue resumes every stopped strand.
func (c *Controller) Continue() {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Emit before releasing, so the listener sees continued before any
	// stopped event from a resumed strand.
	if c.listener != nil {
		c.listener(Event{Kind: EventContinued})
	}
	c.release()
}

// Detach turns the debugger off: it removes all breakpoints and resumes
// every stopped strand. The program then runs as if no breakpoints were set.
func (c *Controller) Detach() {
	c.mu.Lock()
	c.enabled.Store(false)
	clear(c.breakpoints)
	c.release()
	c.mu.Unlock()
}

// release wakes the strands waiting on the current resume channel and
// replaces it. The caller must hold c.mu.
func (c *Controller) release() {
	close(c.resume)
	c.resume = make(chan struct{})
}
