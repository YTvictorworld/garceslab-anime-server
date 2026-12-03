# Subtitle-language decision follows the probed tracks (#44)

Date: 2026-11
Files: `internal/torrents/autoselect/track_select.go`, `docs/features/subtitle-autoselect.md`

## 2026-11 (auto-select: the subtitle-language decision follows the probed tracks, #44)

- **Ranked languages** (`internal/torrents/autoselect/track_select.go`): a candidate's score now
  depends on the position of the matched language in the preference list. Before, any
  preferred language scored the same, so with `es-419, spa, es, spanish, eng, en, english` an
  English-only release counted as "has the preferred subtitles", probing stopped at it and the
  log printed the first preference ("has spa subs"). Now Spanish beats English, only the first
  preferred language stops the search (the other candidates are checked within the existing
  limits), and the log names the language actually found (`Kept … (has eng subs)`,
  `No checked candidate has spa subs (3 checked), keeping … (eng only)`).
- **Text subtitles only** (`track_select.go`, `trackprobe/codec.go` `DirectPlayText`): a subtitle
  track counts only if the TV can show it in direct play (ASS/SSA, SRT, WebVTT); image tracks
  (PGS, VobSub, DVB) no longer count. Tracks of v1 cache entries (no codec) count as before.
  The release description in the log marks languages that don't count (`spa(pgs)`,
  `spa(forced)`, `spa(signs)`). See `docs/features/subtitle-autoselect.md`; tests in
  `autoselect/track_decision_test.go` and `trackprobe/codec_test.go`.
