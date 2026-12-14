package transport_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/bal16/thumbwave/host/internal/transport"
)

type udpVectors struct {
	Headers []struct {
		Name      string `json:"name"`
		Version   uint8  `json:"version"`
		Type      uint8  `json:"type"`
		SessionID uint32 `json:"session_id"`
		Counter   uint64 `json:"counter"`
		Hex       string `json:"hex"`
	} `json:"headers"`
	InvalidHeaders []struct {
		Name string `json:"name"`
		Hex  string `json:"hex"`
	} `json:"invalid_headers"`
	InputStates []struct {
		Name    string `json:"name"`
		Seq     uint16 `json:"seq"`
		Buttons uint32 `json:"buttons"`
		LX      int16  `json:"lx"`
		LY      int16  `json:"ly"`
		RX      int16  `json:"rx"`
		RY      int16  `json:"ry"`
		LT      uint8  `json:"lt"`
		RT      uint8  `json:"rt"`
		Hex     string `json:"hex"`
	} `json:"input_states"`
	Motions []struct {
		Name     string     `json:"name"`
		TsUs     uint64     `json:"ts_us"`
		Accel    [3]float32 `json:"accel"`
		Gyro     [3]float32 `json:"gyro"`
		Rotation uint8      `json:"rotation"`
		Hex      string     `json:"hex"`
	} `json:"motions"`
	InvalidMotions []struct {
		Name string `json:"name"`
		Hex  string `json:"hex"`
	} `json:"invalid_motions"`
	Rumbles []struct {
		Name       string `json:"name"`
		RumbleSeq  uint16 `json:"rumble_seq"`
		EffectID   uint16 `json:"effect_id"`
		Op         uint8  `json:"op"`
		Strong     uint16 `json:"strong"`
		Weak       uint16 `json:"weak"`
		DurationMs uint16 `json:"duration_ms"`
		DelayMs    uint16 `json:"delay_ms"`
		Hex        string `json:"hex"`
	} `json:"rumbles"`
	InvalidRumbles []struct {
		Name string `json:"name"`
		Hex  string `json:"hex"`
	} `json:"invalid_rumbles"`
	Lightbars []struct {
		Name      string `json:"name"`
		R         uint8  `json:"r"`
		G         uint8  `json:"g"`
		B         uint8  `json:"b"`
		PlayerLED uint8  `json:"player_led"`
		Hex       string `json:"hex"`
	} `json:"lightbars"`
	Touchpads []struct {
		Name     string `json:"name"`
		Contacts []struct {
			Active     bool   `json:"active"`
			TrackingID uint8  `json:"tracking_id"`
			X          uint16 `json:"x"`
			Y          uint16 `json:"y"`
		} `json:"contacts"`
		Hex string `json:"hex"`
	} `json:"touchpads"`
	InvalidTouchpads []struct {
		Name string `json:"name"`
		Hex  string `json:"hex"`
	} `json:"invalid_touchpads"`
	Pings []struct {
		Name  string `json:"name"`
		Token uint32 `json:"token"`
		TsUs  uint64 `json:"ts_us"`
		Hex   string `json:"hex"`
	} `json:"pings"`
	Pongs []struct {
		Name     string `json:"name"`
		Token    uint32 `json:"token"`
		TsUs     uint64 `json:"ts_us"`
		PeerTsUs uint64 `json:"peer_ts_us"`
		Hex      string `json:"hex"`
	} `json:"pongs"`
}

func loadJSON[T any](t *testing.T, name string) T {
	t.Helper()
	path := filepath.Join("..", "..", "..", "protocol", "testdata", name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
	return out
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("decode hex %q: %v", s, err)
	}
	return b
}

func TestUDPCodecsFromVectors(t *testing.T) {
	v := loadJSON[udpVectors](t, "udp_vectors.json")

	for _, tc := range v.Headers {
		t.Run("header/"+tc.Name, func(t *testing.T) {
			want := mustHex(t, tc.Hex)
			h := transport.DatagramHeader{
				Version:   tc.Version,
				Type:      tc.Type,
				SessionID: tc.SessionID,
				Counter:   tc.Counter,
			}
			got, err := transport.EncodeHeader(h)
			if err != nil {
				t.Fatalf("EncodeHeader: %v", err)
			}
			if !bytes.Equal(got[:], want) {
				t.Fatalf("EncodeHeader got %x, want %x", got[:], want)
			}
			dec, err := transport.DecodeHeader(want)
			if err != nil {
				t.Fatalf("DecodeHeader: %v", err)
			}
			if dec != h {
				t.Fatalf("DecodeHeader got %+v, want %+v", dec, h)
			}
		})
	}

	for _, tc := range v.InvalidHeaders {
		t.Run("invalid_header/"+tc.Name, func(t *testing.T) {
			if _, err := transport.DecodeHeader(mustHex(t, tc.Hex)); err == nil {
				t.Fatalf("DecodeHeader(%s): expected error, got nil", tc.Name)
			}
		})
	}

	for _, tc := range v.InputStates {
		t.Run("input_state/"+tc.Name, func(t *testing.T) {
			want := mustHex(t, tc.Hex)
			p := transport.InputStatePacket{
				Seq: tc.Seq, Buttons: tc.Buttons,
				LX: tc.LX, LY: tc.LY, RX: tc.RX, RY: tc.RY,
				LT: tc.LT, RT: tc.RT,
			}
			got := transport.EncodeInputState(p)
			if !bytes.Equal(got[:], want) {
				t.Fatalf("EncodeInputState got %x, want %x", got[:], want)
			}
			dec, err := transport.DecodeInputState(want)
			if err != nil {
				t.Fatalf("DecodeInputState: %v", err)
			}
			if dec != p {
				t.Fatalf("DecodeInputState got %+v, want %+v", dec, p)
			}
			if _, err := transport.DecodeInputState(want[:len(want)-1]); err == nil {
				t.Fatalf("DecodeInputState short slice: expected error")
			}
		})
	}

	for _, tc := range v.Motions {
		t.Run("motion/"+tc.Name, func(t *testing.T) {
			want := mustHex(t, tc.Hex)
			p := transport.MotionPacket{
				TimestampUs: tc.TsUs,
				Accel:       tc.Accel,
				Gyro:        tc.Gyro,
				Rotation:    tc.Rotation,
			}
			got, err := transport.EncodeMotion(p)
			if err != nil {
				t.Fatalf("EncodeMotion: %v", err)
			}
			if !bytes.Equal(got[:], want) {
				t.Fatalf("EncodeMotion got %x, want %x", got[:], want)
			}
			dec, err := transport.DecodeMotion(want)
			if err != nil {
				t.Fatalf("DecodeMotion: %v", err)
			}
			if dec != p {
				t.Fatalf("DecodeMotion got %+v, want %+v", dec, p)
			}
		})
	}

	for _, tc := range v.InvalidMotions {
		t.Run("invalid_motion/"+tc.Name, func(t *testing.T) {
			if _, err := transport.DecodeMotion(mustHex(t, tc.Hex)); err == nil {
				t.Fatalf("DecodeMotion(%s): expected error, got nil", tc.Name)
			}
		})
	}

	t.Run("encode_motion_rejects_nan", func(t *testing.T) {
		p := transport.MotionPacket{Accel: [3]float32{float32(math.NaN()), 0, 0}}
		if _, err := transport.EncodeMotion(p); err == nil {
			t.Fatalf("EncodeMotion(NaN): expected error")
		}
	})

	for _, tc := range v.Rumbles {
		t.Run("rumble/"+tc.Name, func(t *testing.T) {
			want := mustHex(t, tc.Hex)
			p := transport.RumblePacket{
				RumbleSeq: tc.RumbleSeq, EffectID: tc.EffectID, Op: tc.Op,
				Strong: tc.Strong, Weak: tc.Weak,
				DurationMs: tc.DurationMs, DelayMs: tc.DelayMs,
			}
			got, err := transport.EncodeRumble(p)
			if err != nil {
				t.Fatalf("EncodeRumble: %v", err)
			}
			if !bytes.Equal(got[:], want) {
				t.Fatalf("EncodeRumble got %x, want %x", got[:], want)
			}
			dec, err := transport.DecodeRumble(want)
			if err != nil {
				t.Fatalf("DecodeRumble: %v", err)
			}
			if dec != p {
				t.Fatalf("DecodeRumble got %+v, want %+v", dec, p)
			}
		})
	}

	for _, tc := range v.InvalidRumbles {
		t.Run("invalid_rumble/"+tc.Name, func(t *testing.T) {
			if _, err := transport.DecodeRumble(mustHex(t, tc.Hex)); err == nil {
				t.Fatalf("DecodeRumble(%s): expected error, got nil", tc.Name)
			}
		})
	}

	for _, tc := range v.Lightbars {
		t.Run("lightbar/"+tc.Name, func(t *testing.T) {
			want := mustHex(t, tc.Hex)
			p := transport.LightbarPacket{R: tc.R, G: tc.G, B: tc.B, PlayerLED: tc.PlayerLED}
			got := transport.EncodeLightbar(p)
			if !bytes.Equal(got[:], want) {
				t.Fatalf("EncodeLightbar got %x, want %x", got[:], want)
			}
			dec, err := transport.DecodeLightbar(want)
			if err != nil {
				t.Fatalf("DecodeLightbar: %v", err)
			}
			if dec != p {
				t.Fatalf("DecodeLightbar got %+v, want %+v", dec, p)
			}
		})
	}

	for _, tc := range v.Pings {
		t.Run("ping/"+tc.Name, func(t *testing.T) {
			want := mustHex(t, tc.Hex)
			p := transport.PingPacket{Token: tc.Token, TimestampUs: tc.TsUs}
			got := transport.EncodePing(p)
			if !bytes.Equal(got[:], want) {
				t.Fatalf("EncodePing got %x, want %x", got[:], want)
			}
			dec, err := transport.DecodePing(want)
			if err != nil {
				t.Fatalf("DecodePing: %v", err)
			}
			if dec != p {
				t.Fatalf("DecodePing got %+v, want %+v", dec, p)
			}
		})
	}

	for _, tc := range v.Pongs {
		t.Run("pong/"+tc.Name, func(t *testing.T) {
			want := mustHex(t, tc.Hex)
			p := transport.PongPacket{Token: tc.Token, TimestampUs: tc.TsUs, PeerTimestampUs: tc.PeerTsUs}
			got := transport.EncodePong(p)
			if !bytes.Equal(got[:], want) {
				t.Fatalf("EncodePong got %x, want %x", got[:], want)
			}
			dec, err := transport.DecodePong(want)
			if err != nil {
				t.Fatalf("DecodePong: %v", err)
			}
			if dec != p {
				t.Fatalf("DecodePong got %+v, want %+v", dec, p)
			}
		})
	}

	for _, tc := range v.Touchpads {
		t.Run("touchpad/"+tc.Name, func(t *testing.T) {
			want := mustHex(t, tc.Hex)
			if len(tc.Contacts) != 2 {
				t.Fatalf("expected 2 contacts, got %d", len(tc.Contacts))
			}
			var p transport.TouchpadPacket
			for i := range 2 {
				p.Contacts[i] = transport.TouchpadContact{
					Active:     tc.Contacts[i].Active,
					TrackingID: tc.Contacts[i].TrackingID,
					X:          tc.Contacts[i].X,
					Y:          tc.Contacts[i].Y,
				}
			}
			got, err := transport.EncodeTouchpad(p)
			if err != nil {
				t.Fatalf("EncodeTouchpad: %v", err)
			}
			if !bytes.Equal(got[:], want) {
				t.Fatalf("EncodeTouchpad got %x, want %x", got[:], want)
			}
			dec, err := transport.DecodeTouchpad(want)
			if err != nil {
				t.Fatalf("DecodeTouchpad: %v", err)
			}
			if dec != p {
				t.Fatalf("DecodeTouchpad got %+v, want %+v", dec, p)
			}
		})
	}

	for _, tc := range v.InvalidTouchpads {
		t.Run("invalid_touchpad/"+tc.Name, func(t *testing.T) {
			if _, err := transport.DecodeTouchpad(mustHex(t, tc.Hex)); err == nil {
				t.Fatalf("DecodeTouchpad(%s): expected error, got nil", tc.Name)
			}
		})
	}
}

func TestExpectedPayloadLenAndSeqAfter(t *testing.T) {
	cases := []struct {
		msgType uint8
		wantLen int
		known   bool
	}{
		{transport.MsgInputState, 16, true},
		{transport.MsgMotion, 33, true},
		{transport.MsgTouchpad, 10, true},
		{transport.MsgRumble, 13, true},
		{transport.MsgLightbar, 4, true},
		{transport.MsgPing, 12, true},
		{transport.MsgPong, 20, true},
		{0x99, 0, false},
	}
	for _, tc := range cases {
		got, ok := transport.ExpectedPayloadLen(tc.msgType)
		if got != tc.wantLen || ok != tc.known {
			t.Errorf("ExpectedPayloadLen(0x%02x) = (%d, %v), want (%d, %v)", tc.msgType, got, ok, tc.wantLen, tc.known)
		}
	}

	if !transport.SeqAfter(1, 0) || !transport.SeqAfter(0, 65535) {
		t.Errorf("SeqAfter failed for newer wrapping sequence")
	}
	if transport.SeqAfter(5, 5) || transport.SeqAfter(65535, 0) {
		t.Errorf("SeqAfter failed to reject equal/older sequence")
	}
}
