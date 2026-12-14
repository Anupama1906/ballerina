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

package debugger

import (
	"testing"
	"time"

	"github.com/ballerina-nutcracker/ballerina/bir"
)

const timeout = 5 * time.Second

// loc returns a BIR location for a 1-based line (BIR stores lines 0-based).
func loc(file string, line int) bir.Location {
	return bir.NewLocation(file, line-1, line-1, 0, 0)
}

// newTestController returns a controller whose events are sent to the
// returned channel.
func newTestController() (*Controller, chan Event) {
	c := New()
	events := make(chan Event, 16)
	c.SetListener(func(e Event) { events <- e })
	return c, events
}

func receive(t *testing.T, events chan Event) Event {
	t.Helper()
	select {
	case e := <-events:
		return e
	case <-time.After(timeout):
		t.Fatal("timed out waiting for an event")
		return Event{}
	}
}

func waitDone(t *testing.T, done chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(timeout):
		t.Fatal("timed out waiting for the strand to resume")
	}
}

// stopAsync runs Stop on a new goroutine, like a strand would, and closes
// the returned channel when Stop returns.
func stopAsync(c *Controller, strandID uint64, l bir.Location) chan struct{} {
	done := make(chan struct{})
	go func() {
		c.Stop(strandID, "myorg/app:main", l)
		close(done)
	}()
	return done
}

func TestShouldStop(t *testing.T) {
	c := New()
	c.AddBreakpoint("main.bal", 5)

	tests := []struct {
		name string
		loc  bir.Location
		want bool
	}{
		{"matching line", loc("main.bal", 5), true},
		{"other line", loc("main.bal", 4), false},
		{"other file", loc("other.bal", 5), false},
		{"base name match", loc("modules/x/main.bal", 5), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := c.ShouldStop(&tt.loc); got != tt.want {
				t.Errorf("ShouldStop() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStopBlocksUntilContinue(t *testing.T) {
	c, events := newTestController()
	done := stopAsync(c, 7, loc("main.bal", 5))

	e := receive(t, events)
	want := StopEvent{StrandID: 7, File: "main.bal", Line: 5, Function: "myorg/app:main"}
	if e.Kind != EventStopped || e.Stop != want {
		t.Fatalf("got event %+v, want stopped %+v", e, want)
	}
	select {
	case <-done:
		t.Fatal("Stop returned before Continue")
	case <-time.After(50 * time.Millisecond):
	}

	c.Continue()
	waitDone(t, done)
	if e := receive(t, events); e.Kind != EventContinued {
		t.Fatalf("got event %+v, want continued", e)
	}
}

func TestContinueResumesAllStoppedStrands(t *testing.T) {
	c, events := newTestController()
	done1 := stopAsync(c, 1, loc("main.bal", 5))
	done2 := stopAsync(c, 2, loc("main.bal", 5))
	receive(t, events)
	receive(t, events)

	c.Continue()
	waitDone(t, done1)
	waitDone(t, done2)
}

func TestDetach(t *testing.T) {
	c, events := newTestController()
	c.AddBreakpoint("main.bal", 5)
	done := stopAsync(c, 1, loc("main.bal", 5))
	receive(t, events)

	c.Detach()
	waitDone(t, done)

	l := loc("main.bal", 5)
	if c.ShouldStop(&l) {
		t.Fatal("ShouldStop() = true after Detach")
	}
	// A strand that was already past ShouldStop must not block after Detach.
	waitDone(t, stopAsync(c, 2, l))
}
