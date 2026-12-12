// Package downloader keeps the identifier of a manga chapter download (the feature is parked, see
// ../../README.md) in its own package, so its generated TypeScript type keeps its old name
// (ChapterDownloader_DownloadID).
package downloader

type DownloadID struct {
	Provider      string `json:"provider"`
	MediaId       int    `json:"mediaId"`
	ChapterId     string `json:"chapterId"`
	ChapterNumber string `json:"chapterNumber"`
}
