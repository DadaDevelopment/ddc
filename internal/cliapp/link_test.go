package cliapp

import (
	"strings"
	"testing"
)

func TestLocalAddress(t *testing.T) {
	if got, port, err := localAddress("2283"); err != nil || got != "127.0.0.1:2283" || port != 2283 {
		t.Fatal(got, port, err)
	}
	if got, _, err := localAddress("192.168.1.5:80"); err != nil || got != "192.168.1.5:80" {
		t.Fatal(got, err)
	}
	if _, _, err := localAddress("immich"); err == nil {
		t.Fatal("not a port")
	}
}

func TestLinkServiceFiles(t *testing.T) {
	for _, goos := range []string{"linux", "darwin"} {
		svc, err := linkService(goos, "/home/u", "/opt/my apps/ddc", "foto")
		if err != nil || !strings.Contains(svc.content, "foto") || !strings.Contains(svc.content, "/opt/my apps/ddc") {
			t.Fatal(goos, svc.content, err)
		}
	}
	if _, err := linkStatePath("../x"); err == nil {
		t.Fatal("a name with a path was accepted")
	}
}
