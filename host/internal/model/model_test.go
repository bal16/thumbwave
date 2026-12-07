package model_test

import (
	"math"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/model"
)

func TestInputStateNeutral(t *testing.T) {
	n := model.NeutralInputState(42)
	if !n.IsNeutral() || n.Seq != 42 {
		t.Fatalf("NeutralInputState(42) = %+v, want neutral with seq 42", n)
	}

	nonNeutral := []model.InputState{
		{Buttons: 1},
		{LX: -1},
		{LY: 1},
		{RX: 100},
		{RY: -100},
		{LT: 1},
		{RT: 255},
	}
	for i, s := range nonNeutral {
		if s.IsNeutral() {
			t.Errorf("case %d (%+v): expected IsNeutral() == false", i, s)
		}
	}
}

func TestMotionValidate(t *testing.T) {
	valid := model.Motion{
		TimestampUs: 1000,
		Accel:       [3]float32{0, 9.8, -1.2},
		Gyro:        [3]float32{0.1, -0.2, 0.3},
		Rotation:    3,
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid motion rejected: %v", err)
	}

	invalid := []struct {
		name string
		m    model.Motion
	}{
		{"nan_accel", model.Motion{Accel: [3]float32{float32(math.NaN()), 0, 0}}},
		{"pos_inf_accel", model.Motion{Accel: [3]float32{0, float32(math.Inf(1)), 0}}},
		{"neg_inf_gyro", model.Motion{Gyro: [3]float32{0, 0, float32(math.Inf(-1))}}},
		{"rotation_4", model.Motion{Rotation: 4}},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.m.Validate(); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestRumbleAndFeedbackValidate(t *testing.T) {
	validRumble := model.RumbleEffect{
		Seq:      1,
		ID:       0,
		Op:       model.RumblePlay,
		Strong:   0xffff,
		Weak:     0x8000,
		Duration: 500 * time.Millisecond,
		Delay:    0,
	}
	if err := validRumble.Validate(); err != nil {
		t.Fatalf("valid rumble rejected: %v", err)
	}

	invalidRumbles := []struct {
		name string
		r    model.RumbleEffect
	}{
		{"op_zero", model.RumbleEffect{Op: 0}},
		{"op_unknown", model.RumbleEffect{Op: 99}},
		{"negative_duration", model.RumbleEffect{Op: model.RumblePlay, Duration: -time.Millisecond}},
		{"negative_delay", model.RumbleEffect{Op: model.RumblePlay, Delay: -time.Millisecond}},
	}
	for _, tc := range invalidRumbles {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.r.Validate(); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}

	if err := (model.Feedback{}).Validate(); err == nil {
		t.Fatal("empty Feedback must fail Validate")
	}
	if err := (model.Feedback{Rumble: &validRumble}).Validate(); err != nil {
		t.Fatalf("valid Rumble feedback rejected: %v", err)
	}
	badRumble := model.RumbleEffect{Op: 0}
	if err := (model.Feedback{Rumble: &badRumble}).Validate(); err == nil {
		t.Fatal("invalid Rumble inside Feedback must fail Validate")
	}
	rgb := [3]uint8{10, 20, 30}
	if err := (model.Feedback{Lightbar: &rgb}).Validate(); err != nil {
		t.Fatalf("valid Lightbar feedback rejected: %v", err)
	}
	led := uint8(0x04)
	if err := (model.Feedback{PlayerLED: &led}).Validate(); err != nil {
		t.Fatalf("valid PlayerLED feedback rejected: %v", err)
	}
}
