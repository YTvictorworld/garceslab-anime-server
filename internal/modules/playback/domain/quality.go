package domain

// Qualities and their encoded tiers (plan #100, §4.2). "Original" is the file as it is (played
// directly, or its video copied); the lower qualities are converted by the server; "Auto" lists
// the encoded tiers so the player switches between them by the measured speed.

// Quality is what the person picks in the player's quality menu.
type Quality string

const (
	QualityOriginal Quality = "original"
	Quality1080p    Quality = "1080p"
	Quality720p     Quality = "720p"
	Quality480p     Quality = "480p"
	QualityAuto     Quality = "auto"
)

// MaxTiers is the most encoded tiers a session offers.
const MaxTiers = 3

// Tier is one encoded output: the video is scaled to fit Width×Height (keeping its shape) and
// encoded at VideoKbps, never above MaxKbps.
type Tier struct {
	Quality   Quality
	Width     int
	Height    int
	VideoKbps int
	MaxKbps   int
}

// standardTiers are the lower qualities, best first.
func standardTiers() []Tier {
	return []Tier{
		{Quality: Quality1080p, Width: 1920, Height: 1080, VideoKbps: 6000, MaxKbps: 6600},
		{Quality: Quality720p, Width: 1280, Height: 720, VideoKbps: 3000, MaxKbps: 3300},
		{Quality: Quality480p, Width: 854, Height: 480, VideoKbps: 1200, MaxKbps: 1400},
	}
}

// originalSizeRates are the bitrates for converting the video at its own size (a device that
// can't play the video, a file without a usable seek index), by the smallest box it fits in.
func originalSizeRates() []Tier {
	return []Tier{
		{Width: 854, Height: 480, VideoKbps: 1200, MaxKbps: 1400},
		{Width: 1280, Height: 720, VideoKbps: 3000, MaxKbps: 3300},
		{Width: 1920, Height: 1080, VideoKbps: 6000, MaxKbps: 6600},
		{Width: 2560, Height: 1440, VideoKbps: 10000, MaxKbps: 11000},
		{Width: 3840, Height: 2160, VideoKbps: 16000, MaxKbps: 17600},
	}
}

// knownQuality reports whether q is a quality the menu offers ("" is not: the ladder maps a
// missing quality to original first).
func knownQuality(q Quality) bool {
	switch q {
	case QualityOriginal, Quality1080p, Quality720p, Quality480p, QualityAuto:
		return true
	}
	return false
}

// outputBox is the size the video is converted at when it keeps its own size: the source's,
// shrunk to the device's largest height, rounded down to even numbers (H.264 with 4:2:0 chroma
// needs them).
func outputBox(v *VideoStream, p ClientProfile) (width, height int) {
	width, height = v.Width, v.Height
	if p.MaxHeight > 0 && height > p.MaxHeight {
		if height > 0 {
			width = width * p.MaxHeight / height
		}
		height = p.MaxHeight
	}
	return width &^ 1, height &^ 1
}

// OfferedTiers returns the lower qualities a session of this source on this device offers: the
// standard tiers no larger than the video (a "1080p" release in 1920×800 still offers 1080p)
// and no taller than the device shows, at most MaxTiers.
func OfferedTiers(v *VideoStream, p ClientProfile) []Tier {
	if v == nil {
		return nil
	}
	var out []Tier
	for _, t := range standardTiers() {
		if p.MaxHeight > 0 && t.Height > p.MaxHeight {
			continue
		}
		if v.Width < t.Width && v.Height < t.Height {
			continue
		}
		out = append(out, t)
		if len(out) == MaxTiers {
			break
		}
	}
	return out
}

// originalSizeTier is the tier for converting the video at its own size.
func originalSizeTier(v *VideoStream, p ClientProfile) Tier {
	w, h := outputBox(v, p)
	rates := originalSizeRates()
	pick := rates[len(rates)-1]
	for _, r := range rates {
		if w <= r.Width && h <= r.Height {
			pick = r
			break
		}
	}
	return Tier{Quality: QualityOriginal, Width: w, Height: h, VideoKbps: pick.VideoKbps, MaxKbps: pick.MaxKbps}
}

// startTier is the tier "Auto" starts on: the best one whose bitrate, with the audio, fits the
// device's measured bandwidth; the best one when the bandwidth is unknown; the lowest when none
// fits.
func startTier(tiers []Tier, bandwidthKbps, audioKbps int) Quality {
	if len(tiers) == 0 {
		return ""
	}
	if bandwidthKbps <= 0 {
		return tiers[0].Quality
	}
	for _, t := range tiers {
		if t.MaxKbps+audioKbps <= bandwidthKbps {
			return t.Quality
		}
	}
	return tiers[len(tiers)-1].Quality
}
