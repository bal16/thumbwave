package control_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/control"
	"github.com/bal16/thumbwave/host/internal/profile"
	"github.com/bal16/thumbwave/host/internal/session"
)

func TestClientRoundTrip(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "thumbwaved.sock")
	exp := time.Now().Add(2 * time.Minute).UTC().Truncate(time.Second)
	pairedAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

	api := &stubAPI{
		pairResp: control.PairResponse{
			URI:       "thumbwave://pair?v=0&host=192.168.1.10:47800&pk=abc&tok=xyz&name=desk",
			Token:     "xyz",
			ExpiresAt: exp,
		},
		statusResp: control.StatusResponse{
			HostName:       "desk",
			TCPPort:        47800,
			UDPPort:        47801,
			ActiveSessions: 1,
			TrustedDevices: 1,
		},
		devices: []session.TrustedDevice{
			{ID: "0123456789abcdef", PublicKey: "pk1", Name: "Pixel 8", PairedAt: pairedAt},
		},
		revokeOK: true,
	}

	srv, err := control.NewServer(sockPath, api)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Close(ctx)
	})

	client := control.NewClient(sockPath)
	ctx := context.Background()

	pair, err := client.Pair(ctx)
	if err != nil {
		t.Fatalf("Pair: %v", err)
	}
	if pair.URI != api.pairResp.URI || pair.Token != api.pairResp.Token || !pair.ExpiresAt.Equal(exp) {
		t.Fatalf("Pair got %+v, want %+v", pair, api.pairResp)
	}

	st, err := client.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !reflect.DeepEqual(st, api.statusResp) {
		t.Fatalf("Status got %+v, want %+v", st, api.statusResp)
	}

	devs, err := client.ListDevices(ctx)
	if err != nil {
		t.Fatalf("ListDevices: %v", err)
	}
	if len(devs) != 1 || devs[0].ID != "0123456789abcdef" || devs[0].Name != "Pixel 8" {
		t.Fatalf("ListDevices got %+v", devs)
	}

	if err := client.RevokeDevice(ctx, "0123456789abcdef"); err != nil {
		t.Fatalf("RevokeDevice: %v", err)
	}
	if api.revokedID != "0123456789abcdef" {
		t.Fatalf("revokedID got %q", api.revokedID)
	}
}

func TestClientRevokeNotFoundAndUnreachableSocket(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "thumbwaved.sock")
	api := &stubAPI{revokeOK: false}

	srv, err := control.NewServer(sockPath, api)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Close(ctx)
	})

	client := control.NewClient(sockPath)
	err = client.RevokeDevice(context.Background(), "missing")
	if !errors.Is(err, control.ErrDeviceNotFound) {
		t.Fatalf("RevokeDevice missing got %v, want ErrDeviceNotFound", err)
	}

	deadClient := control.NewClient(filepath.Join(t.TempDir(), "nope.sock"))
	if _, err := deadClient.Status(context.Background()); err == nil {
		t.Fatalf("expected error on unreachable socket")
	}
}

func TestClientProfileCRUDAndErrors(t *testing.T) {
	store, err := profile.OpenStore(filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	sockPath := filepath.Join(t.TempDir(), "thumbwaved.sock")
	api := &stubAPI{profiles: store}

	srv, err := control.NewServer(sockPath, api)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Close(ctx)
	})

	ctx := context.Background()
	client := control.NewClient(sockPath)

	listResp, err := client.ListProfiles(ctx)
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	if listResp.ActiveID != "default-generic" || len(listResp.Profiles) != 5 {
		t.Fatalf("ListProfiles = %+v", listResp)
	}

	created, err := client.CreateProfile(ctx, profile.Profile{
		ID:   "metroid",
		Name: "Metroid Prime",
		Mode: profile.ModeGenericDSU,
		Motion: profile.MotionProfile{
			Enabled:     true,
			TargetHz:    120,
			Activation:  profile.ActivationHoldLT,
			Sensitivity: 1.2,
			Deadzone:    0.02,
		},
	})
	if err != nil {
		t.Fatalf("CreateProfile: %v", err)
	}
	if created.ID != "metroid" {
		t.Fatalf("created = %+v", created)
	}

	if _, err := client.UseProfile(ctx, "metroid", nil); err != nil {
		t.Fatalf("UseProfile: %v", err)
	}
	if err := client.DeleteProfile(ctx, "eden-motion"); !errors.Is(err, control.ErrBuiltInProfile) {
		t.Fatalf("DeleteProfile(built-in) = %v, want ErrBuiltInProfile", err)
	}
	if err := client.DeleteProfile(ctx, "metroid"); err != nil {
		t.Fatalf("DeleteProfile(metroid): %v", err)
	}
	if err := client.DeleteProfile(ctx, "missing"); !errors.Is(err, control.ErrProfileNotFound) {
		t.Fatalf("DeleteProfile(missing) = %v, want ErrProfileNotFound", err)
	}
}
