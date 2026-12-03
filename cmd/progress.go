package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type progressBar struct {
	label    string
	total    int64
	done     *atomic.Int64
	start    time.Time
	active   bool
	drawn    atomic.Bool
	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}
}

func startProgress(label string, total int64, done *atomic.Int64, quiet bool) *progressBar {
	pb := &progressBar{
		label: label,
		total: total,
		done:  done,
		start: time.Now(),
	}
	if quiet || total <= 0 || done == nil || !isTTY(os.Stderr) {
		return pb
	}

	pb.active = true
	pb.stopCh = make(chan struct{})
	pb.doneCh = make(chan struct{})

	go pb.run()
	return pb
}

func (pb *progressBar) run() {
	defer close(pb.doneCh)

	// Avoid flashing a bar for near-instant operations.
	delay := time.NewTimer(150 * time.Millisecond)
	select {
	case <-pb.stopCh:
		delay.Stop()
		return
	case <-delay.C:
	}

	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()

	pb.render()
	for {
		select {
		case <-pb.stopCh:
			return
		case <-ticker.C:
			pb.render()
		}
	}
}

func (pb *progressBar) render() {
	completed := pb.done.Load()
	if completed > pb.total {
		completed = pb.total
	}
	pct := float64(completed) / float64(pb.total)
	if pct < 0 {
		pct = 0
	} else if pct > 1 {
		pct = 1
	}

	const barWidth = 24
	filled := int(pct * barWidth)
	if filled > barWidth {
		filled = barWidth
	}
	bar := strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled)

	elapsed := time.Since(pb.start)
	secs := elapsed.Seconds()
	var rate float64
	if secs > 0 {
		rate = float64(completed) / secs
	}

	pb.drawn.Store(true)
	fmt.Fprintf(os.Stderr, "\r\033[K%s [%s] %3d%%  %s / %s  (%s/s)  %.1fs",
		styleCyan(os.Stderr, fmt.Sprintf("%-11s", pb.label)),
		bar,
		int(pct*100),
		formatSize(uint64(completed)),
		formatSize(uint64(pb.total)),
		formatSize(uint64(rate)),
		secs,
	)
}

func (pb *progressBar) Stop() {
	if !pb.active {
		return
	}
	pb.stopOnce.Do(func() {
		close(pb.stopCh)
		<-pb.doneCh
		if pb.drawn.Load() {
			fmt.Fprint(os.Stderr, "\r\033[K")
		}
	})
}
