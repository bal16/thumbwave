package transport_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/bal16/thumbwave/host/internal/transport"
)

type controlVectors struct {
	MaxPayloadBytes int `json:"max_payload_bytes"`
	Messages        []struct {
		Name string          `json:"name"`
		Type uint8           `json:"type"`
		JSON json.RawMessage `json:"json"`
	} `json:"messages"`
	ForwardCompat []struct {
		Name string          `json:"name"`
		Type uint8           `json:"type"`
		JSON json.RawMessage `json:"json"`
	} `json:"forward_compat"`
}

func TestControlCodecsFromVectors(t *testing.T) {
	v := loadJSON[controlVectors](t, "control_vectors.json")
	if v.MaxPayloadBytes != transport.MaxControlPayloadSize {
		t.Fatalf("vector max_payload_bytes=%d, want %d", v.MaxPayloadBytes, transport.MaxControlPayloadSize)
	}

	for _, tc := range v.Messages {
		t.Run("roundtrip/"+tc.Name, func(t *testing.T) {
			wire := append([]byte{tc.Type}, tc.JSON...)
			gotType, msg, err := transport.DecodeControl(wire)
			if err != nil {
				t.Fatalf("DecodeControl(%s): %v", tc.Name, err)
			}
			if gotType != tc.Type {
				t.Fatalf("msg_type got 0x%02x, want 0x%02x", gotType, tc.Type)
			}

			reencoded, err := transport.EncodeControl(msg)
			if err != nil {
				t.Fatalf("EncodeControl(%s): %v", tc.Name, err)
			}
			if reencoded[0] != tc.Type {
				t.Fatalf("reencoded type got 0x%02x, want 0x%02x", reencoded[0], tc.Type)
			}

			var wantCompact, gotCompact bytes.Buffer
			if err := json.Compact(&wantCompact, tc.JSON); err != nil {
				t.Fatalf("compact want: %v", err)
			}
			if err := json.Compact(&gotCompact, reencoded[1:]); err != nil {
				t.Fatalf("compact got: %v", err)
			}
			if !bytes.Equal(gotCompact.Bytes(), wantCompact.Bytes()) {
				t.Fatalf("reencoded json mismatch:\n got: %s\nwant: %s", gotCompact.String(), wantCompact.String())
			}
		})
	}

	for _, tc := range v.ForwardCompat {
		t.Run("forward_compat/"+tc.Name, func(t *testing.T) {
			wire := append([]byte{tc.Type}, tc.JSON...)
			gotType, msg, err := transport.DecodeControl(wire)
			if err != nil {
				t.Fatalf("DecodeControl(%s): %v", tc.Name, err)
			}
			if gotType != transport.CtrlStopAll {
				t.Fatalf("got type 0x%02x, want 0x%02x", gotType, transport.CtrlStopAll)
			}
			stopAll, ok := msg.(transport.StopAll)
			if !ok || stopAll.RumbleSeq != 99 {
				t.Fatalf("got %#v, want StopAll{RumbleSeq: 99}", msg)
			}
		})
	}
}

func TestControlCodecErrors(t *testing.T) {
	t.Run("empty_frame", func(t *testing.T) {
		if _, _, err := transport.DecodeControl(nil); err == nil {
			t.Fatal("expected error for empty frame")
		}
	})

	t.Run("unknown_type_returns_sentinel", func(t *testing.T) {
		gotType, msg, err := transport.DecodeControl([]byte{0xFE, '{', '}'})
		if !errors.Is(err, transport.ErrUnknownControlType) || gotType != 0xFE || msg != nil {
			t.Fatalf("got (%#x, %#v, %v), want (0xfe, nil, ErrUnknownControlType)", gotType, msg, err)
		}
	})

	t.Run("malformed_json", func(t *testing.T) {
		if _, _, err := transport.DecodeControl([]byte{transport.CtrlStopAll, '{'}); err == nil {
			t.Fatal("expected error for malformed JSON")
		}
	})

	t.Run("oversized_decode", func(t *testing.T) {
		big := make([]byte, 1+transport.MaxControlPayloadSize+1)
		big[0] = transport.CtrlDisconnect
		if _, _, err := transport.DecodeControl(big); !errors.Is(err, transport.ErrControlPayloadTooLarge) {
			t.Fatalf("got %v, want ErrControlPayloadTooLarge", err)
		}
	})

	t.Run("oversized_encode", func(t *testing.T) {
		bigMsg := transport.Disconnect{Message: string(bytes.Repeat([]byte("a"), transport.MaxControlPayloadSize))}
		if _, err := transport.EncodeControl(bigMsg); !errors.Is(err, transport.ErrControlPayloadTooLarge) {
			t.Fatalf("got %v, want ErrControlPayloadTooLarge", err)
		}
	})
}
