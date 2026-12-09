package model

import "testing"

func TestDefaultSettingsValid(testingContext *testing.T) {
	if err := Defaults().Settings.Validate(); err != nil {
		testingContext.Fatal(err)
	}
}
func TestRejectInvalidSettings(testingContext *testing.T) {
	cases := []func(*Settings){func(settings *Settings) { settings.MTU = 1200 }, func(settings *Settings) { settings.IPv6CIDR = "127.0.0.1/8" }, func(settings *Settings) { settings.DoHURL = "http://resolver.test" }, func(settings *Settings) { settings.BypassCIDRs = []string{"0.0.0.0/0"} }, func(settings *Settings) { settings.Theme = "unknown" }}
	for index, change := range cases {
		settings := Defaults().Settings
		change(&settings)
		if err := settings.Validate(); err == nil {
			testingContext.Fatalf("invalid settings accepted: %d", index)
		}
	}
}
func TestProxyURLSafelyEncodesCredentials(testingContext *testing.T) {
	profile := Profile{Host: "::1", Port: 1080, Username: "a@b", Password: "p:/?#"}
	if profile.ProxyURL() != "socks5://a%40b:p%3A%2F%3F%23@[::1]:1080" {
		testingContext.Fatal(profile.ProxyURL())
	}
}
func TestRejectZeroBypass(testingContext *testing.T) {
	if _, err := ParsePrefix("::/0"); err == nil {
		testingContext.Fatal("default bypass accepted")
	}
}

func TestRejectInvalidHealthTargetAndBootstrap(testingContext *testing.T) {
	for _, target := range []string{":443", "example.com:0", "example.com:65536", "example.com:https", "https://example.com:443"} {
		settings := Defaults().Settings
		settings.HealthTarget = target
		if err := settings.Validate(); err == nil {
			testingContext.Fatal("invalid health target accepted", target)
		}
	}
	settings := Defaults().Settings
	settings.DoHBootstrap = "0.0.0.0"
	if err := settings.Validate(); err == nil {
		testingContext.Fatal("unspecified DoH bootstrap accepted")
	}
	if _, err := ParsePrefix("fe80::1%eth0"); err == nil {
		testingContext.Fatal("scoped bypass address accepted")
	}
}
