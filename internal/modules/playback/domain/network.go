package domain

// Network is where the device connects from (plan #100, §4.2): the security module classifies
// the request's address; playback only uses it for the default quality. It changes no access
// rule (the tailnet still counts as home for access).
type Network string

const (
	NetworkLAN      Network = "lan"
	NetworkTailnet  Network = "tailnet"
	NetworkInternet Network = "internet"
)

// ParseNetwork reads the classifier's answer; anything unknown counts as the internet (the
// cautious default: a lower quality that plays rather than the original that stalls).
func ParseNetwork(s string) Network {
	switch Network(s) {
	case NetworkLAN, NetworkTailnet:
		return Network(s)
	}
	return NetworkInternet
}

// DefaultQuality is the quality a start without one gets: the original at home, Auto away (the
// owner's away-from-home upload is about 3.8 Mbps, a 1080p release needs about 8.8).
func DefaultQuality(n Network) Quality {
	if n == NetworkLAN {
		return QualityOriginal
	}
	return QualityAuto
}

// ParseQuality reads a quality a client sent: "" (none) gives the network's default; an unknown
// one is refused.
func ParseQuality(s string, n Network) (Quality, bool) {
	if s == "" {
		return DefaultQuality(n), true
	}
	q := Quality(s)
	return q, knownQuality(q)
}

// NetworkClass is where a device is for a remembered quality: "home" on the LAN, "away" on the
// tailnet and the internet (the same split as the default quality).
func NetworkClass(n Network) string {
	if n == NetworkLAN {
		return "home"
	}
	return "away"
}

// PickQuality is the quality a start asks for: one it names outright (old clients, the TV),
// else the person's pick remembered for where the device is now (byNetwork, keyed by
// NetworkClass), else "" (the network's default). A pick made at home never applies away: the
// original that plays at home would stall on a slower connection.
func PickQuality(explicit string, byNetwork map[string]string, n Network) string {
	if explicit != "" {
		return explicit
	}
	return byNetwork[NetworkClass(n)]
}
