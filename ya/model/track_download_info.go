package model

type TrackDownloadInfo struct {
	Host string `xml:"host"`
	Path string `xml:"path"`
	Ts   string `xml:"ts"`
	S    string `xml:"s"`
}
