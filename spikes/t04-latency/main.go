// PROTOTYPE (Phase 0 / T0.4): Throwaway LAN UDP + uinput latency measurement spike.
// Never import from host/ or android/. Plaintext UDP is permitted here per Phase 0 Spike Rules.
package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"math"
	"net"
	"os"
	"os/signal"
	"sort"
	"sync"
	"syscall"
	"time"
)

const (
	reqSize  = 15 // seq(u32) + client_tx_ns(u64) + btn(u8) + lx(i16)
	echoSize = 20 // seq(u32) + client_tx_ns(u64) + host_uinput_ns(u64)
)

func main() {
	mode := flag.String("mode", "host", "run mode: host, client, or loopback")
	addr := flag.String("addr", "", "UDP address (default :47801 for host, 127.0.0.1:47801 for client, 127.0.0.1:0 for loopback)")
	count := flag.Int("count", 500, "number of packets to send (client/loopback)")
	rate := flag.Int("rate", 120, "packet send rate in Hz (client/loopback)")
	timeout := flag.Duration("timeout", 500*time.Millisecond, "tail wait for echoes after last send")
	flag.Parse()

	var err error
	switch *mode {
	case "host":
		listenAddr := *addr
		if listenAddr == "" {
			listenAddr = ":47801"
		}
		err = runHostMode(listenAddr)
	case "client":
		targetAddr := *addr
		if targetAddr == "" {
			targetAddr = "127.0.0.1:47801"
		}
		err = runClient(targetAddr, *count, *rate, *timeout)
	case "loopback":
		listenAddr := *addr
		if listenAddr == "" {
			listenAddr = "127.0.0.1:0"
		}
		err = runLoopback(listenAddr, *count, *rate, *timeout)
	default:
		err = fmt.Errorf("unknown -mode %q (use host, client, or loopback)", *mode)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func runHostMode(listenAddr string) error {
	gp, err := createMinimalGamepad()
	if err != nil {
		return err
	}
	defer gp.close()

	udpAddr, err := net.ResolveUDPAddr("udp", listenAddr)
	if err != nil {
		return fmt.Errorf("resolve udp %q: %w", listenAddr, err)
	}
	conn, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		return fmt.Errorf("listen udp %q: %w", listenAddr, err)
	}
	defer conn.Close()

	fmt.Printf("PROTOTYPE T0.4 host listening on %s (Ctrl-C to stop)\n", conn.LocalAddr())

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		_ = conn.Close()
	}()

	return serveHost(conn, gp)
}

func runLoopback(listenAddr string, count, rate int, timeout time.Duration) error {
	gp, err := createMinimalGamepad()
	if err != nil {
		return err
	}
	defer gp.close()

	udpAddr, err := net.ResolveUDPAddr("udp", listenAddr)
	if err != nil {
		return fmt.Errorf("resolve udp %q: %w", listenAddr, err)
	}
	conn, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		return fmt.Errorf("listen udp %q: %w", listenAddr, err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := serveHost(conn, gp); err != nil && !errors.Is(err, net.ErrClosed) {
			fmt.Fprintf(os.Stderr, "host error: %v\n", err)
		}
	}()

	clientErr := runClient(conn.LocalAddr().String(), count, rate, timeout)
	_ = conn.Close()
	wg.Wait()
	return clientErr
}

func serveHost(conn *net.UDPConn, gp *minimalGamepad) error {
	var in [64]byte
	var out [echoSize]byte

	for {
		n, remote, err := conn.ReadFromUDP(in[:])
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("udp read: %w", err)
		}
		t0 := time.Now()
		if n < reqSize {
			continue
		}

		seq := binary.LittleEndian.Uint32(in[0:4])
		clientTxNs := binary.LittleEndian.Uint64(in[4:12])
		btn := in[12] & 1
		lx := int16(binary.LittleEndian.Uint16(in[13:15]))

		if err := gp.emitState(btn, lx); err != nil {
			return fmt.Errorf("uinput emit: %w", err)
		}
		hostUinputNs := uint64(max(time.Since(t0).Nanoseconds(), 0))

		binary.LittleEndian.PutUint32(out[0:4], seq)
		binary.LittleEndian.PutUint64(out[4:12], clientTxNs)
		binary.LittleEndian.PutUint64(out[12:20], hostUinputNs)
		if _, err := conn.WriteToUDP(out[:], remote); err != nil && !errors.Is(err, net.ErrClosed) {
			return fmt.Errorf("udp write: %w", err)
		}
	}
}

func runClient(targetAddr string, count, rate int, timeout time.Duration) error {
	if count <= 0 {
		return fmt.Errorf("-count must be > 0")
	}
	if rate <= 0 {
		return fmt.Errorf("-rate must be > 0")
	}

	raddr, err := net.ResolveUDPAddr("udp", targetAddr)
	if err != nil {
		return fmt.Errorf("resolve %q: %w", targetAddr, err)
	}
	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return fmt.Errorf("dial %q: %w", targetAddr, err)
	}
	defer conn.Close()

	base := time.Now()
	rttHalfUs := make([]float64, 0, count)
	hostDeltaUs := make([]float64, 0, count)
	seen := make([]bool, count)

	recvDone := make(chan error, 1)
	go func() {
		var buf [64]byte
		received := 0
		for received < count {
			n, err := conn.Read(buf[:])
			if err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					recvDone <- nil
					return
				}
				recvDone <- err
				return
			}
			rxNs := uint64(max(time.Since(base).Nanoseconds(), 0))
			if n < echoSize {
				continue
			}
			seq := binary.LittleEndian.Uint32(buf[0:4])
			if int(seq) >= count || seen[seq] {
				continue
			}
			seen[seq] = true
			received++

			clientTxNs := binary.LittleEndian.Uint64(buf[4:12])
			hostUinputNs := binary.LittleEndian.Uint64(buf[12:20])

			var rttNs uint64
			if rxNs >= clientTxNs {
				rttNs = rxNs - clientTxNs
			}
			rttHalfUs = append(rttHalfUs, float64(rttNs)/2000.0)
			hostDeltaUs = append(hostDeltaUs, float64(hostUinputNs)/1000.0)
		}
		recvDone <- nil
	}()

	interval := time.Second / time.Duration(rate)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var pkt [reqSize]byte
	for seq := 0; seq < count; seq++ {
		if seq > 0 {
			<-ticker.C
		}
		txNs := uint64(max(time.Since(base).Nanoseconds(), 0))
		btn := uint8(seq & 1)
		lx := int16(((seq % 65) - 32) * 1000)

		binary.LittleEndian.PutUint32(pkt[0:4], uint32(seq))
		binary.LittleEndian.PutUint64(pkt[4:12], txNs)
		pkt[12] = btn
		binary.LittleEndian.PutUint16(pkt[13:15], uint16(lx))

		if _, err := conn.Write(pkt[:]); err != nil {
			return fmt.Errorf("udp write seq=%d: %w", seq, err)
		}
	}

	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	if err := <-recvDone; err != nil {
		return fmt.Errorf("udp read: %w", err)
	}

	printSummary(targetAddr, count, rate, rttHalfUs, hostDeltaUs)
	return nil
}

func printSummary(target string, sent, rate int, rttHalfUs, hostDeltaUs []float64) {
	received := len(rttHalfUs)
	lossPct := 100.0 * float64(sent-received) / float64(sent)

	fmt.Printf("T0.4 Latency Spike (PROTOTYPE) -> %s (%d Hz)\n", target, rate)
	fmt.Printf("Sent: %d | Received: %d | Loss: %.2f%%\n\n", sent, received, lossPct)
	if received == 0 {
		fmt.Println("No echoes received.")
		return
	}

	rStats := computeStats(rttHalfUs)
	hStats := computeStats(hostDeltaUs)

	fmt.Printf("%-20s %10s %10s %10s %10s %10s\n", "Metric (us)", "min", "p50", "p95", "p99", "max")
	fmt.Printf("%-20s %10.2f %10.2f %10.2f %10.2f %10.2f\n",
		"RTT/2", rStats.min, rStats.p50, rStats.p95, rStats.p99, rStats.max)
	fmt.Printf("%-20s %10.2f %10.2f %10.2f %10.2f %10.2f\n",
		"host_uinput_delta", hStats.min, hStats.p50, hStats.p95, hStats.p99, hStats.max)
}

type stats struct {
	min, p50, p95, p99, max float64
}

func computeStats(samples []float64) stats {
	sorted := make([]float64, len(samples))
	copy(sorted, samples)
	sort.Float64s(sorted)
	return stats{
		min: sorted[0],
		p50: percentile(sorted, 0.50),
		p95: percentile(sorted, 0.95),
		p99: percentile(sorted, 0.99),
		max: sorted[len(sorted)-1],
	}
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}
