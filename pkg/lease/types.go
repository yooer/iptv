package lease

// MaxQuota 是单模块最大授权数。
const MaxQuota = 10000

// Resources 是云平台下发的资源（IPTV 台标包等）。
type Resources struct {
	Logos *LogoPack `json:"logos,omitempty"`
}

// LogoPack 是台标包描述。
type LogoPack struct {
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Version string `json:"version"`
	Count   int    `json:"count"`
}
