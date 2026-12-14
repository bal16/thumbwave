package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	devPath := flag.String("device", "/dev/uhid", "path to uhid device")
	selftest := flag.Bool("selftest", false, "run automated probe, send sample input, hold, and exit")
	hold := flag.Duration("hold", 3*time.Second, "hold duration in -selftest mode")
	pulse := flag.Bool("pulse", true, "stream neutral keepalive input reports at 20 Hz")
	flag.Parse()

	log.SetFlags(log.Ltime | log.Lmicroseconds)

	dev, err := Open(*devPath, DeviceOptions{
		OnLog: func(msg string) {
			log.Println(msg)
		},
		OnOutput: func(out DualSenseOutput) {
			log.Printf("UHID_OUTPUT 0x02: flags=(%02x,%02x,%02x) rumble=(%v L=%d R=%d) lightbar=(%v %02x,%02x,%02x) leds=(%v 0x%02x)",
				out.ValidFlag0, out.ValidFlag1, out.ValidFlag2,
				out.HasRumble, out.MotorLeft, out.MotorRight,
				out.HasLightbar, out.Lightbar[0], out.Lightbar[1], out.Lightbar[2],
				out.HasPlayerLEDs, out.PlayerLEDs)
		},
	})
	if err != nil {
		log.Fatalf("open failed: %v", err)
	}
	defer func() {
		if err := dev.Close(); err != nil {
			log.Printf("close error: %v", err)
		}
	}()

	if err := dev.Create(); err != nil {
		log.Fatalf("create failed: %v", err)
	}
	log.Printf("created virtual DualSense (0x%04x:0x%04x) on %s", DualSenseVendorID, DualSenseProductID, *devPath)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var seq uint8
	send := func(in DualSenseInput) {
		in.Seq = seq
		seq++
		if err := dev.SendInput(in); err != nil {
			log.Printf("send input error: %v", err)
		}
	}

	neutral := DualSenseInput{LX: 0x80, LY: 0x80, RX: 0x80, RY: 0x80, DPad: DPadNeutral}

	if *selftest {
		send(neutral)
		time.Sleep(150 * time.Millisecond)

		tap := neutral
		tap.Cross = true
		tap.LX = 0x20
		send(tap)
		time.Sleep(100 * time.Millisecond)

		send(neutral)
		log.Printf("selftest holding for %s...", *hold)
		select {
		case <-time.After(*hold):
		case <-ctx.Done():
		}
		fmt.Println("selftest complete")
		return
	}

	log.Println("interactive mode: press Enter to tap Cross, Ctrl+C to exit")
	send(neutral)

	if !*pulse {
		<-ctx.Done()
		return
	}

	tapCh := make(chan struct{}, 1)
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			select {
			case tapCh <- struct{}{}:
			default:
			}
		}
	}()

	var crossUntil time.Time
	ticker := time.NewTicker(50 * time.Millisecond) // 20 Hz keepalive
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tapCh:
			crossUntil = time.Now().Add(150 * time.Millisecond)
			in := neutral
			in.Cross = true
			send(in)
			log.Println("tapped Cross (150ms)")
		case <-ticker.C:
			in := neutral
			in.Cross = time.Now().Before(crossUntil)
			send(in)
		}
	}
}
