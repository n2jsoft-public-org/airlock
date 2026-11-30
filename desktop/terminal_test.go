package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTerminalRunsWithInput(t *testing.T) {
	var mu sync.Mutex
	var events []termEvent
	prompted := make(chan struct{}, 1)
	term := &terminal{emit: func(ev termEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
		if strings.Contains(ev.Output, "code:") {
			prompted <- struct{}{}
		}
	}}
	go func() {
		<-prompted
		if err := term.Input("123456"); err != nil {
			t.Errorf("Input() = %v", err)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := term.Run(ctx, "sign in", "sh", "-c", `printf "code: "; read c; echo "got $c"`); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	var out strings.Builder
	for _, ev := range events {
		out.WriteString(ev.Output)
	}
	if !strings.Contains(out.String(), "got 123456") {
		t.Fatalf("output = %q, want the typed code echoed", out.String())
	}
	if first, last := events[0], events[len(events)-1]; first.Command != `sh -c printf "code: "; read c; echo "got $c"` || !last.Done || last.Err != "" {
		t.Fatalf("first = %+v, last = %+v", first, last)
	}
	if err := term.Input("late"); err == nil {
		t.Fatal("Input() after the command ended succeeded")
	}
}
