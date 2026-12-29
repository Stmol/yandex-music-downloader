package ui

import "ya-music/utils"

func downloadLogger(client downloadClient) *utils.DownloadLogger {
	if client == nil || client.Logger() == nil {
		return utils.NewDiscardDownloadLogger()
	}

	return client.Logger()
}
