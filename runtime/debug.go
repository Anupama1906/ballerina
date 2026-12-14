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

package runtime

import (
	"github.com/ballerina-nutcracker/ballerina/runtime/internal/debugger"
	"github.com/ballerina-nutcracker/ballerina/runtime/internal/exec"
)

type (
	DebugEvent     = debugger.Event
	DebugEventKind = debugger.EventKind
	DebugStopEvent = debugger.StopEvent
)

const (
	DebugEventStopped   = debugger.EventStopped
	DebugEventContinued = debugger.EventContinued
)

// Debugger controls breakpoints in a running program.
type Debugger struct {
	c *debugger.Controller
}

// EnableDebugger installs the debug hook in the interpreter. It must be
// called before the first Init, because the interpreter reads the hook
// without synchronisation once Ballerina code starts running.
func (rt *Runtime) EnableDebugger() *Debugger {
	c := debugger.New()
	exec.SetDebugHook(c)
	return &Debugger{c: c}
}

// AddBreakpoint adds a breakpoint at a 1-based line of a source file.
func (d *Debugger) AddBreakpoint(file string, line int) { d.c.AddBreakpoint(file, line) }

// Continue resumes every strand stopped at a breakpoint.
func (d *Debugger) Continue() { d.c.Continue() }

// Detach removes all breakpoints and resumes every stopped strand.
func (d *Debugger) Detach() { d.c.Detach() }

// SetListener sets the function that receives debugger events. It is called
// on the interpreter's goroutines, so it must not block.
func (d *Debugger) SetListener(l func(DebugEvent)) { d.c.SetListener(l) }
