# Watching episodes in the web player
<!-- summary: The web player's episode flow, with the TV's rules: every episode resumes from its own position, an episode counts as watched at its credits or 85 % (retried until the server confirms), the watched eye on episode rows and in the player, "Mark as watched and continue", Skip filler and recaps, and the Up next card -->

The TV app has had this flow for a while; since #386 the web player (the browser player, the
desktop app's built-in player, online streaming and transcoding all share it) follows the **same
rules**. The TV's own pages explain them in more depth:
[episode progress](https://github.com/YTvictorworld/garceslab-anime-tv/blob/main/docs/features/episode-progress.md)
and [episode resume](https://github.com/YTvictorworld/garceslab-anime-tv/blob/main/docs/features/episode-resume.md).

## Every episode resumes from its own position

The server keeps one position per episode and profile ([Resume position of each
episode](episode-resume-positions.md)). The web used the watch history, which keeps only the
**last episode opened** of a show: opening episode 5 for a few seconds made episode 6 start over.
Now:

- **The player** resumes the episode from its own saved position, from **10 s** in up to **90 %**
  (earlier or later it starts from the beginning). An episode without its own position (saved
  before the server kept one per episode) uses the watch history when that is for this episode.
  A watched episode (left at 90 % or more, or marked `completed` and left at or near the start)
  starts from the beginning; a completed episode watched again and left halfway resumes there.
  The player waits for the watch history before it starts, as before, and for the episode's own
  positions **at most 1.5 s**; after that the watch history decides alone.
- **The progress bars** on the anime page's episodes (library, torrent and debrid streaming) and
  on Continue watching (the row asks for all its anime in one request, `?mediaIds=...`) show each
  episode's own position, from 5 % to 90 %, with the minutes left.
- Positions are saved by the server while the episode plays, as before (nothing changed there).

Code: `seanime-web/src/app/(main)/_features/episode-watch/resume-position.ts`, the hooks in
`api/hooks/continuity.hooks.ts`; tests `resume-position.test.ts`.

## When an episode counts as watched

An episode is saved as watched (the profile's list progress becomes its number) when playback
reaches **the start of its ending credits or 85 % of its runtime, whichever comes first**. Before
it was a fixed 80 %.

- **Credits:** the file's Ending / ED / Outro / Credits chapter in the second half of the episode,
  else AniSkip's ending: the same times the Up next card and the skip buttons use. An ending that
  starts before **70 %** of the runtime, or at the very end, isn't trusted; then 85 % alone applies.
- **Leaving earlier never marks the episode.** Closing the player, the next episode or another
  page only keep the position. To mark it earlier, use the eye or "Mark as watched and continue".
- **A rewatch never moves the progress back:** the automatic save is dropped when the list already
  has the episode (rewatching episode 3 with progress 10 keeps 10). This is checked before every
  send, retries included; when the list can't be read, the save waits and is retried (it is never
  sent blind). The eye and "Mark as watched and continue" save what you ask for.
- The player tells the server the episode is completed at the same moment (the event plugins and
  global playlists hear, once per loaded file). When you unmarked the episode with the eye during
  this playback, the event says so (`keepProgress`) and the server doesn't mark it again: neither
  the media core nor a global playlist, which still moves on to the next episode. Plugins see the
  flag too. If you unmark it within 15 s after that event, the unmark is checked again 3 s later
  and once more after those 15 s, in case the server was still saving the completion: only when
  the list shows the episode watched again is progress N − 1 written again (a plain write that
  leaves other queued saves alone; progress moved further ahead, e.g. on the TV, is kept).
- With the server setting **Automatically update progress** off, nothing is marked by
  itself, as before; the eye and "Mark as watched and continue" still work.

### The save is retried until the server confirms it

The save is an `update-progress` request (`POST /api/v1/library/anime-entry/update-progress`),
sent as the profile that is watching, through a small queue kept in the browser (localStorage,
`garceslab-completion-saves`):

- **Retries while watching:** a failed request (server error, timeout, no network) is sent again
  after 2 s, 5 s, 15 s, 30 s and then every 60 s, up to 8 retries per page load.
- **Right away** when the player leaves the episode, when the tab is hidden and when the browser
  is back online.
- **On the next page load**, only as **the same profile** on **the same server**. A save from an
  earlier page load is dropped when the list already has the episode (watched since, maybe on
  the TV), so it can't move the progress back.
- **One save per episode:** an episode of a profile is one entry with at most one request in
  flight, so leaving, hiding the tab and a timed retry at the same time still send one request.
- **Several tabs** share the stored queue: each change re-reads it and writes only its own save.
  A save that is sent or cancelled leaves a dated mark, so no tab writes it back (also when its own
  request for it was still out), and a tab forgets those when the other tab changes the queue. A
  save missing for any other reason (two tabs writing at the same moment) is written back by the
  tab that holds it, except when a tab of an older version wrote the queue in its old format (no
  marks to tell the cases apart). Asking for an episode explicitly again always saves it.
- **Unmarking drops later saves:** marking an episode unwatched with an eye (row or player) first
  drops the queued saves of that anime's later episodes (in any tab) and waits for one already
  sent, so the lower progress reaches the server last.
- **Given up** when the server refuses the request itself (400, 404, 409, 422), after 30 attempts
  in total, or after 7 days.

Code: `completion-save-queue.ts` (the rules, tested with a fake clock and server in
`completion-save-queue.test.ts`), `completion-save.tsx` (the browser's side),
`use-video-core-episode-watch.ts` (the player); the rules in `mark-watched.ts`
(`mark-watched.test.ts`).

## Marking an episode watched yourself

### The eye on episode rows

Every main episode in the anime page's lists (library episodes, torrent and debrid streaming) has
an **eye** next to its other buttons: an **open eye** (brand colour) = watched (the list progress
is at or past the episode), a **slashed, dimmed eye** = not watched. A click toggles it, without
asking:

- **Mark as watched** saves progress = N, **mark as unwatched** saves N − 1 (list progress is a
  count: the episodes before stay watched).
- When a click changes more than that one episode, a short toast says so: "Marked 5–8 as watched"
  (progress was 4), or "Episode 7 and later marked unwatched (progress 6)" (progress was 12).
- The eye and the watched look of the cards change at once; the server's answer refetches the
  entry. If the save fails, the server's error shows and the eye goes back.
- Specials and NCs have no eye.

### The eye in the player

The player's controls have the same eye next to Previous / Next for episodes the list tracks. It
shows the playing episode's state and changes at once after a click, and when the episode reaches
its credits or 85 % and saves itself. **The automatic save respects it:** marked with the eye,
reaching the credits or 85 % doesn't save again; unmarked with the eye (before or after those
points), they don't mark it again during this playback. Unmarking while the automatic save is
still being sent or retried drops it first, so the lower progress reaches the server last.

### "Mark as watched and continue?"

Pressing **Next episode** while more than 90 s and 8 % of the episode are left, on an episode that
isn't watched yet (before both its credits and 85 %, no save under way, not watched in the list),
opens a card in the corner:

- **Mark as watched and continue**: saves the episode as watched (the same retried save), then
  plays the next one;
- **Continue without marking** (focused, so a stray Enter never marks anything): plays the next one;
- **Cancel** (or Esc): stays.

Otherwise Next plays the next episode at once, as before.

## Skip filler and recaps

The player's **Settings → Skip Filler & Recaps** (off by default) makes **Next** and **auto next**
jump over filler and recap episodes, using the anime's episode tags ([Episode
tags](episode-tags.md)). MIX episodes and episodes the tags don't list are kept. It falls back to
the plain next episode when the anime ends on filler, or when the episode to land on isn't
downloaded (library files). It applies everywhere the player plays "next": library files, torrent
and debrid streaming (a batch torrent plays the file of that episode) and online streaming (when
the provider doesn't list the chosen episode, the one after the current one plays). The
setting is one of the player settings the TV and the web share (`shared.skipFillerEpisodes`, see
[Shared player preferences](profiles.md#shared-player-preferences)): it follows the profile to
other browsers and to the TV's "Skip filler and recaps". (Before #393 it was saved in
`web.mediaCore.skipFillerEpisodes`; a profile saved then keeps it.)

The Up next card says what it skips: "Skipping filler episodes 64–109".

## The Up next card

The web player used to jump to the next episode the moment the video ended. Now a card comes up in
the bottom-right corner **while the episode still plays**, with the next episode's picture, title,
tag pill (FILLER, RECAP, MIX...) and a **Next episode** button that fills up over a countdown:

- It comes up when the **ending credits start** (when they are near the end), or in the **last
  90 s** without them, at the latest in the last 20 s; never in the first half or during the
  opening. Countdown: **15 s**.
- **Watch credits** hides it until the episode ends; it then comes back once with a **10 s**
  countdown, and **Cancel** stops it for this episode.
- At zero it plays the next episode, so **auto next keeps working**. Auto Next off: no card. Paused
  (not at the end): the countdown waits.
- **Picture in picture and the mini player** have no card: the end of the video plays the next
  episode at once, as before.
- **Torrent and debrid streaming without auto-select**, where the next episode needs a torrent to be
  picked: during the credits the card has no countdown (a click opens the torrent search); the
  countdown only runs once the episode has ended.
- For a show **still airing** whose next episode hasn't aired yet, there is nothing to play: a note
  says "Episode 1128 airs Sun, Dec 7, 9:30 AM" (in the profile's Time zone setting, see
  [web-seasons-and-time-zone.md](web-seasons-and-time-zone.md); Automatic is the browser's zone), or "Episode 1130 hasn't aired yet" when the schedule doesn't say
  when. The Next button is hidden then; it comes back by itself once the episode has aired.
- Global playlists and watch parties keep their own way of moving on.

Code: `up-next.ts`, `up-next-countdown.ts` (the countdown ticks on its own, so the player's
frequent re-renders can't hold it), `next-episode.ts`, `video-core-up-next.tsx`; tests
`up-next.test.ts`, `next-episode.test.ts`.
