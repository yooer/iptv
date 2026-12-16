package sysmode

const (
	Gateway = "gateway"
	IPTV    = "iptv"
)

func Valid(m string) bool {
	return m == Gateway || m == IPTV
}

func Read() string {
	return IPTV
}
