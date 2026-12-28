package mkvparser

import (
	"time"

	"seanime/internal/modules/playback/domain"
)

// SourceHeader maps the parsed Matroska header to the playback decision's input (plan #100,
// §3.2): the description is then built by domain.DescribeSource, without reading the file again.
// sizeBytes is the file's size (the debrid file's length), 0 when unknown.
func SourceHeader(md *Metadata, sizeBytes int64) domain.SourceHeader {
	h := domain.SourceHeader{
		Container: domain.ContainerMatroska,
		SizeBytes: sizeBytes,
	}
	if md == nil {
		return h
	}
	if md.Duration > 0 {
		h.Duration = time.Duration(md.Duration * float64(time.Second))
	}
	for _, t := range md.Tracks {
		ht := domain.HeaderTrack{
			Number:   t.Number,
			Type:     headerTrackType(t.Type),
			CodecID:  t.CodecID,
			Name:     t.Name,
			Language: trackLanguage(t),
			Default:  t.Default,
			Forced:   t.Forced,
		}
		if t.CodecPrivate != "" {
			ht.CodecPrivate = []byte(t.CodecPrivate)
		}
		if t.Video != nil {
			ht.Width = int(t.Video.PixelWidth)
			ht.Height = int(t.Video.PixelHeight)
			ht.DefaultDuration = time.Duration(t.ParserDefaultDuration)
		}
		if t.Audio != nil {
			ht.Channels = int(t.Audio.Channels)
		}
		h.Tracks = append(h.Tracks, ht)
	}
	for _, c := range md.Cues {
		h.Cues = append(h.Cues, domain.HeaderCue{Time: time.Duration(c.Time), Track: int64(c.Track)})
	}
	return h
}

func headerTrackType(t TrackType) domain.HeaderTrackType {
	switch t {
	case TrackTypeVideo:
		return domain.HeaderTrackVideo
	case TrackTypeAudio:
		return domain.HeaderTrackAudio
	case TrackTypeSubtitle:
		return domain.HeaderTrackSubtitle
	}
	return domain.HeaderTrackOther
}

// trackLanguage is the track's language as the file says it: the legacy code, else the IETF
// tag, else "" (unlike getLanguageCode, which guesses English for the subtitle menus).
func trackLanguage(t *TrackInfo) string {
	if t.Language != "" && t.Language != "und" {
		return t.Language
	}
	if t.LanguageIETF != "" && t.LanguageIETF != "und" {
		return t.LanguageIETF
	}
	return ""
}
