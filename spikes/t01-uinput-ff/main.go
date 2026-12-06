// PROTOTYPE (Phase 0 / T0.1): Virtual gamepad uinput + Force Feedback spike.
//
// Question: Does a thin Go ioctl wrapper over /dev/uinput create a virtual gamepad
// recognized by evtest/fftest/games and cleanly handle FF upload/play/stop/erase/gain?
//
// Run:
//
//	go run .                     # x360 identity, waits for fftest/game rumble
//	go run . -identity custom    # custom VID/PID identity
//	go run . -selftest           # automated FF upload -> play -> gain -> stop -> erase check
//	go run . -demo-input         # also pulses BTN_SOUTH every 2s for evtest checks
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"syscall"
	"time"
	"unsafe"
)

type storedEffect struct {
	ID       int16
	Type     uint16
	Strong   uint16
	Weak     uint16
	LengthMs uint16
	DelayMs  uint16
	Playing  bool
}

func main() {
	identityFlag := flag.String("identity", "x360", "device identity profile: x360 | custom")
	selfTest := flag.Bool("selftest", false, "run automated evdev FF upload/play/gain/stop/erase test and exit")
	demoInput := flag.Bool("demo-input", false, "pulse BTN_SOUTH every 2s so evtest shows live input")
	flag.Parse()

	fmt.Println("=== PROTOTYPE T0.1: Go uinput + Force Feedback Spike ===")
	fmt.Println("Question: Can thin Go ioctls create a virtual gamepad and handle FF upload/play/stop/erase/gain?")

	id, err := identityFor(*identityFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	gp, err := createVirtualGamepad(id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create virtual gamepad: %v\n", err)
		os.Exit(1)
	}
	defer func() {
		fmt.Println("\nShutting down and destroying virtual gamepad...")
		_ = gp.close()
	}()

	fmt.Printf("Created:  %q (bus=0x%02x vid=0x%04x pid=0x%04x ver=0x%04x)\n",
		gp.identity.Name, gp.identity.Bustype, gp.identity.Vendor, gp.identity.Product, gp.identity.Version)
	fmt.Printf("Sysname:  %s\n", gp.sysname)
	fmt.Printf("EventDev: %s\n", gp.eventPath)
	if gp.eventPath != "" && !*selfTest {
		fmt.Printf("\nTry in another terminal:\n  evtest %s\n  fftest %s\n\n", gp.eventPath, gp.eventPath)
	}

	// Signal handling for clean teardown
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	done := make(chan struct{})
	go func() {
		select {
		case sig := <-sigCh:
			fmt.Printf("\nReceived %s\n", sig)
			_ = gp.close()
		case <-done:
		}
	}()

	if *demoInput {
		go func() {
			t := time.NewTicker(2 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-done:
					return
				case <-t.C:
					_ = gp.emit(evKey, btnSouth, 1)
					_ = gp.sync()
					fmt.Println("[INPUT] BTN_SOUTH down")
					time.Sleep(150 * time.Millisecond)
					_ = gp.emit(evKey, btnSouth, 0)
					_ = gp.sync()
					fmt.Println("[INPUT] BTN_SOUTH up")
				}
			}
		}()
	}

	if *selfTest {
		go func() {
			// Give udev a tiny moment to settle permissions if needed
			time.Sleep(150 * time.Millisecond)
			if err := runSelfTest(gp.eventPath); err != nil {
				fmt.Fprintf(os.Stderr, "[SELFTEST] FAILED: %v\n", err)
			} else {
				fmt.Println("[SELFTEST] PASSED: all FF ioctls and EV_FF events succeeded")
			}
			time.Sleep(100 * time.Millisecond)
			_ = gp.close()
		}()
	}

	// FF state (in-memory only)
	effects := map[int16]*storedEffect{}
	gain := uint16(0xffff) // 100%

	printState := func() {
		ids := make([]int, 0, len(effects))
		for k := range effects {
			ids = append(ids, int(k))
		}
		sort.Ints(ids)
		fmt.Printf("  STATE: gain=%d%% (0x%04x) | effects=%d", int(uint32(gain)*100/0xffff), gain, len(ids))
		if len(ids) == 0 {
			fmt.Println(" []")
			return
		}
		fmt.Print(" [")
		for i, k := range ids {
			ef := effects[int16(k)]
			if i > 0 {
				fmt.Print(", ")
			}
			effStrong := uint16(uint32(ef.Strong) * uint32(gain) / 0xffff)
			effWeak := uint16(uint32(ef.Weak) * uint32(gain) / 0xffff)
			status := "idle"
			if ef.Playing {
				status = "PLAYING"
			}
			fmt.Printf("id=%d %s strong=0x%04x(eff=0x%04x) weak=0x%04x(eff=0x%04x) len=%dms delay=%dms",
				ef.ID, status, ef.Strong, effStrong, ef.Weak, effWeak, ef.LengthMs, ef.DelayMs)
		}
		fmt.Println("]")
	}

	fmt.Println("Listening for kernel EV_UINPUT / EV_FF events (Ctrl+C to stop)...")
	for {
		ev, err := gp.readEvent()
		if err != nil {
			if errors.Is(err, os.ErrClosed) || errors.Is(err, io.EOF) || errors.Is(err, syscall.EBADF) {
				break
			}
			fmt.Fprintf(os.Stderr, "read error: %v\n", err)
			break
		}

		switch ev.Type {
		case evUinput:
			switch ev.Code {
			case uiFFUpload:
				var up uinputFFUpload
				up.RequestID = uint32(ev.Value)
				if err := ioctl(gp.file.Fd(), uiBeginFFUpload, uintptr(unsafe.Pointer(&up))); err != nil {
					fmt.Fprintf(os.Stderr, "[FF_UPLOAD] UI_BEGIN_FF_UPLOAD error: %v\n", err)
					continue
				}
				strong, weak := up.Effect.Rumble()
				up.Retval = 0
				effects[up.Effect.ID] = &storedEffect{
					ID:       up.Effect.ID,
					Type:     up.Effect.Type,
					Strong:   strong,
					Weak:     weak,
					LengthMs: up.Effect.Replay.Length,
					DelayMs:  up.Effect.Replay.Delay,
				}
				if err := ioctl(gp.file.Fd(), uiEndFFUpload, uintptr(unsafe.Pointer(&up))); err != nil {
					fmt.Fprintf(os.Stderr, "[FF_UPLOAD] UI_END_FF_UPLOAD error: %v\n", err)
					continue
				}
				fmt.Printf("[FF_UPLOAD] req=%d id=%d type=0x%02x strong=0x%04x weak=0x%04x len=%dms delay=%dms\n",
					up.RequestID, up.Effect.ID, up.Effect.Type, strong, weak, up.Effect.Replay.Length, up.Effect.Replay.Delay)
				printState()

			case uiFFErase:
				var er uinputFFErase
				er.RequestID = uint32(ev.Value)
				if err := ioctl(gp.file.Fd(), uiBeginFFErase, uintptr(unsafe.Pointer(&er))); err != nil {
					fmt.Fprintf(os.Stderr, "[FF_ERASE] UI_BEGIN_FF_ERASE error: %v\n", err)
					continue
				}
				delete(effects, int16(er.EffectID))
				er.Retval = 0
				if err := ioctl(gp.file.Fd(), uiEndFFErase, uintptr(unsafe.Pointer(&er))); err != nil {
					fmt.Fprintf(os.Stderr, "[FF_ERASE] UI_END_FF_ERASE error: %v\n", err)
					continue
				}
				fmt.Printf("[FF_ERASE]  req=%d id=%d\n", er.RequestID, er.EffectID)
				printState()
			}

		case evFF:
			if ev.Code == ffGain {
				gain = uint16(ev.Value)
				fmt.Printf("[FF_GAIN]   gain=%d%% (0x%04x)\n", int(uint32(gain)*100/0xffff), gain)
				printState()
				continue
			}
			ef, ok := effects[int16(ev.Code)]
			if !ok {
				fmt.Printf("[EV_FF]     unknown effect id=%d value=%d\n", ev.Code, ev.Value)
				continue
			}
			if ev.Value > 0 {
				ef.Playing = true
				fmt.Printf("[FF_PLAY]   id=%d count=%d\n", ef.ID, ev.Value)
			} else {
				ef.Playing = false
				fmt.Printf("[FF_STOP]   id=%d\n", ef.ID)
			}
			printState()
		}
	}

	close(done)
}

// runSelfTest acts like a minimal fftest client against eventPath.
func runSelfTest(eventPath string) error {
	if eventPath == "" {
		return fmt.Errorf("could not resolve /dev/input/eventX path")
	}
	f, err := os.OpenFile(eventPath, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("open %s: %w", eventPath, err)
	}
	defer f.Close()

	// 1. Upload FF_RUMBLE effect
	var eff ffEffect
	eff.Type = ffRumble
	eff.ID = -1 // let kernel allocate ID
	eff.Replay = ffReplay{Length: 500, Delay: 10}
	eff.SetRumble(0xC000, 0x4000)

	if err := ioctl(f.Fd(), eviocSFF, uintptr(unsafe.Pointer(&eff))); err != nil {
		return fmt.Errorf("EVIOCSFF upload: %w", err)
	}
	fmt.Printf("[SELFTEST] uploaded effect -> assigned id=%d\n", eff.ID)
	time.Sleep(50 * time.Millisecond)

	writeEv := func(evType, code uint16, value int32) error {
		ev := inputEvent{Type: evType, Code: code, Value: value}
		buf := (*[unsafe.Sizeof(inputEvent{})]byte)(unsafe.Pointer(&ev))[:]
		_, err := f.Write(buf)
		return err
	}

	// 2. Play effect
	if err := writeEv(evFF, uint16(eff.ID), 1); err != nil {
		return fmt.Errorf("write EV_FF play: %w", err)
	}
	time.Sleep(80 * time.Millisecond)

	// 3. Set FF_GAIN to 50%
	if err := writeEv(evFF, ffGain, 0x8000); err != nil {
		return fmt.Errorf("write FF_GAIN: %w", err)
	}
	time.Sleep(80 * time.Millisecond)

	// 4. Stop effect
	if err := writeEv(evFF, uint16(eff.ID), 0); err != nil {
		return fmt.Errorf("write EV_FF stop: %w", err)
	}
	time.Sleep(80 * time.Millisecond)

	// 5. Erase effect
	if err := ioctl(f.Fd(), eviocRmFF, uintptr(eff.ID)); err != nil {
		return fmt.Errorf("EVIOCRMFF erase: %w", err)
	}
	return nil
}
