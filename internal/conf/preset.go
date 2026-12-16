package conf

// Preset 是软件转码预设（libx264）。
type Preset struct {
	Name    string `json:"name"`
	Width   int    `json:"width"`   // 0 表示保持原分辨率
	Height  int    `json:"height"`  // 0 表示保持原分辨率
	Bitrate int    `json:"bitrate"` // 视频码率 kbit/s
}

// Presets 是内置的转码预设。
var Presets = []Preset{
	{Name: "1080p", Width: 1920, Height: 1080, Bitrate: 6000},
	{Name: "720p", Width: 1280, Height: 720, Bitrate: 3000},
	{Name: "576p", Width: 1024, Height: 576, Bitrate: 2000},
	{Name: "480p", Width: 854, Height: 480, Bitrate: 1200},
	{Name: "orig", Bitrate: 4000},
}

// PresetByName 按名称查找预设，没有时返回 nil。
func PresetByName(name string) *Preset {
	for i := range Presets {
		if Presets[i].Name == name {
			return &Presets[i]
		}
	}
	return nil
}
