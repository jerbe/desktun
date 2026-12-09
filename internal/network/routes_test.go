package network

import "testing"

func TestDarwinRouteOwnershipAndConflicts(testingContext *testing.T) {
	cases := []struct {
		name     string
		output   string
		mutation Mutation
		wanted   string
	}{
		{"own split route", "0/1 link#24 USc utun201", Mutation{Prefix: "0.0.0.0/1", Interface: "utun201"}, "present"},
		{"other VPN", "0/1 link#25 USc utun202", Mutation{Prefix: "0.0.0.0/1", Interface: "utun201"}, "conflict"},
		{"different gateway", "192.0.2.1 10.0.0.2 UGHS en0", Mutation{Prefix: "192.0.2.1/32", Interface: "en0", Gateway: "10.0.0.1"}, "conflict"},
		{"reusable bypass", "192.0.2.1 10.0.0.2 UGH en0", Mutation{Prefix: "192.0.2.1/32", Interface: "en0", Gateway: "10.0.0.1", AllowExisting: true}, "present"},
		{"external replacement during restore", "192.0.2.1 10.0.0.2 UGHS en0", Mutation{Prefix: "192.0.2.1/32", Interface: "en0", Gateway: "10.0.0.1", Before: "absent"}, "absent"},
		{"owned route still present during restore", "192.0.2.1 10.0.0.1 UGHS en0", Mutation{Prefix: "192.0.2.1/32", Interface: "en0", Gateway: "10.0.0.1", Before: "absent"}, "present"},
		{"IPv6 scoped route", "fe80::%en0/64 link#7 US en0", Mutation{Prefix: "fe80::/64", Interface: "en0"}, "present"},
		{"absent", "default 10.0.0.1 UGSc en0", Mutation{Prefix: "128.0.0.0/1", Interface: "utun201"}, "absent"},
	}
	for _, scenario := range cases {
		testingContext.Run(scenario.name, func(testingContext *testing.T) {
			if actual := darwinRouteCurrent(scenario.output, scenario.mutation); actual != scenario.wanted {
				testingContext.Fatalf("got %s, want %s", actual, scenario.wanted)
			}
		})
	}
}
