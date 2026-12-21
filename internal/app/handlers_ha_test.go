package app

import (
	"testing"
	"time"
)

func TestClearHAButtonStateIgnoresStaleGeneration(t *testing.T) {
	application := newTestApp(t)
	const buttonID = int64(7)

	staleGeneration := application.pressHAButtonState(buttonID, time.Hour)
	currentGeneration := application.pressHAButtonState(buttonID, time.Hour)
	application.clearHAButtonState(buttonID, staleGeneration)

	application.haMu.Lock()
	stateAfterStaleCallback := application.haStates[buttonID]
	application.haMu.Unlock()
	if stateAfterStaleCallback != "on" {
		t.Fatalf("state after stale timer = %q, want on", stateAfterStaleCallback)
	}

	application.clearHAButtonState(buttonID, currentGeneration)
	application.haMu.Lock()
	stateAfterCurrentCallback := application.haStates[buttonID]
	application.haMu.Unlock()
	if stateAfterCurrentCallback != "off" {
		t.Fatalf("state after current timer = %q, want off", stateAfterCurrentCallback)
	}
}
