package main

import "testing"

func TestParseLinkArgs(t *testing.T) {
	opts, err := parseLinkArgs([]string{"2283", "--name", "foto", "--service"})
	if err != nil || opts.Action != "connect" || opts.Target != "2283" || opts.Name != "foto" || !opts.Service {
		t.Fatalf("%+v %v", opts, err)
	}
	opts, err = parseLinkArgs([]string{"rm", "foto"})
	if err != nil || opts.Action != "rm" || opts.Name != "foto" {
		t.Fatalf("%+v %v", opts, err)
	}
	if _, err := parseLinkArgs([]string{"2283"}); err == nil {
		t.Fatal("a link without a name was accepted")
	}
}

func TestLinkHelp(t *testing.T) {
	if !wantsHelp([]string{"--help"}) || !wantsHelp([]string{"2283", "-h"}) || wantsHelp([]string{"2283", "--name", "foto"}) {
		t.Fatal("wrong reading of --help")
	}
}
