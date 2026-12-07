package model

type DownloadInfo struct {
	BitrateInKbps   int    `json:"bitrateInKbps"`
	Codec           string `json:"codec"`
	DownloadInfoURL string `json:"downloadInfoUrl"`
}
