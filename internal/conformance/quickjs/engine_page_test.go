package main

import (
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/conformance"
)

func TestEngineJSInterrupt(t *testing.T) {
	realm, err := (engineJS{}).NewRealm(conformance.JSHost{})
	if err != nil {
		t.Fatal(err)
	}
	defer realm.Close()
	finished := make(chan error, 1)
	go func() { finished <- realm.Run("interrupt.js", `while (true) {}`) }()
	time.Sleep(10 * time.Millisecond)
	realm.Interrupt()
	select {
	case err := <-finished:
		if err == nil || !strings.Contains(err.Error(), "interrupt") {
			t.Fatalf("Run after interrupt = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Interrupt did not stop the script")
	}
}
