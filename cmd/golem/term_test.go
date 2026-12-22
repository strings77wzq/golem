package main

import "testing"

func TestIsPiped(t *testing.T) {
	result := isPiped()
	if !result {
		t.Log("isPiped returned false; test is running in a TTY")
	}
}

func TestIsInputTTY(t *testing.T) {
	_ = isInputTTY()
}

func TestIsOutputTTY(t *testing.T) {
	_ = isOutputTTY()
}

func TestIsPipedConsistency(t *testing.T) {
	if isPiped() != (!isInputTTY() || !isOutputTTY()) {
		t.Errorf("isPiped inconsistent with TTY state")
	}
}

func TestIsTTYIdempotent(t *testing.T) {
	in1, in2 := isInputTTY(), isInputTTY()
	if in1 != in2 {
		t.Error("isInputTTY not idempotent")
	}
	out1, out2 := isOutputTTY(), isOutputTTY()
	if out1 != out2 {
		t.Error("isOutputTTY not idempotent")
	}
}
