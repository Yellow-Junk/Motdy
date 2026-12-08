package sysinfo

import "testing"

func TestSlow(t *testing.T) {
	if !Slow("PublicIp") {
		t.Error("PublicIp needs the network and is slow")
	}
	for _, name := range []string{"MemoryPercent", "Time", "PrivateIp", "NoSuchThing"} {
		if Slow(name) {
			t.Errorf("%s is read live", name)
		}
	}
}
