package activity

import (
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	OnlineWindow       = 5 * time.Minute
	SampleEvery        = time.Minute
	BucketLength       = 5 * time.Minute
	BucketsKept        = 7 * 24 * int(time.Hour/BucketLength)
	HourLength         = time.Hour
	HoursKept          = 31 * 24
	SightingsKept      = 24 * time.Hour
	PlayGap            = OnlineWindow
	fileName           = "activity.json"
	unreadableName     = "activity.unreadable.json"
	playFileName       = "play.json"
	unreadablePlayName = "play.unreadable.json"
	dayLayout          = "2006-01-02"
	UnknownBuild       = ""
	UnknownPlatform    = "unknown"
	secondsInWindow    = int64(OnlineWindow / time.Second)
)

type Client struct {
	Build    string
	Platform string
}

var UnknownClient = Client{}

func (c Client) platform() string {
	return cmp.Or(c.Platform, UnknownPlatform)
}

type Presence struct {
	PlayerID string `json:"player_id"`
	Client   string `json:"client"`
	Platform string `json:"platform"`
	LastSeen int64  `json:"last_seen"`
}

type Play struct {
	Seconds  int64 `json:"seconds"`
	Sessions int   `json:"sessions"`
	FirstAt  int64 `json:"first_at"`
	LastAt   int64 `json:"last_at"`
}

type PlatformDay struct {
	Players     int   `json:"players"`
	PlaySeconds int64 `json:"play_seconds"`
}

func (p Presence) OnlineAt(now time.Time) bool {
	return now.Unix()-p.LastSeen < secondsInWindow
}

type Bucket struct {
	Start int64 `json:"start"`
	Peak  int   `json:"peak"`
}

type Day struct {
	Date         string                 `json:"date"`
	PeakOnline   int                    `json:"peak_online"`
	PeakOnlineAt int64                  `json:"peak_online_at"`
	Players      int                    `json:"players"`
	Signups      int                    `json:"signups"`
	Samples      int                    `json:"samples"`
	OnlineSum    int64                  `json:"online_sum"`
	Platforms    map[string]PlatformDay `json:"platforms,omitempty"`
}

func (d Day) detached() Day {
	d.Platforms = maps.Clone(d.Platforms)
	return d
}

type Record struct {
	Count int    `json:"count"`
	Date  string `json:"date"`
	At    int64  `json:"at"`
}

type Records struct {
	Since       string `json:"since"`
	PeakOnline  Record `json:"peak_online"`
	MostPlayers Record `json:"most_players"`
	MostSignups Record `json:"most_signups"`
}

type History struct {
	Buckets []Bucket `json:"buckets"`
	Hours   []Bucket `json:"hours"`
	Days    []Day    `json:"days"`
	Records Records  `json:"records"`
}

type stored struct {
	Buckets              []Bucket            `json:"buckets"`
	Hours                []Bucket            `json:"hours"`
	Days                 []Day               `json:"days"`
	TodayPlayers         []string            `json:"today_players"`
	TodayPlatformPlayers map[string][]string `json:"today_platform_players,omitempty"`
}

type playedBy map[string]map[string]Play

type storedPlay struct {
	Players playedBy `json:"players"`
}

type sighting struct {
	client Client
	at     time.Time
}

type playerSet map[string]struct{}

type Tracker struct {
	mutex                sync.Mutex
	path                 string
	playPath             string
	now                  func() time.Time
	seen                 map[string]sighting
	buckets              []Bucket
	hours                []Bucket
	days                 []Day
	todayPlayers         playerSet
	todayPlatformPlayers map[string]playerSet
	played               playedBy
	playChanged          bool
}

func NewTracker(now func() time.Time) *Tracker {
	return &Tracker{
		now: now, seen: map[string]sighting{}, todayPlayers: playerSet{},
		todayPlatformPlayers: map[string]playerSet{}, played: playedBy{},
	}
}

func Open(dir string, now func() time.Time) (*Tracker, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	tracker := NewTracker(now)
	tracker.path = filepath.Join(dir, fileName)
	tracker.playPath = filepath.Join(dir, playFileName)
	var play storedPlay
	switch readable, err := readStored(tracker.playPath, &play); {
	case err != nil:
		return nil, err
	case !readable:
		if err := os.Rename(tracker.playPath, filepath.Join(dir, unreadablePlayName)); err != nil {
			return nil, err
		}
	case play.Players != nil:
		tracker.played = play.Players
	}
	var saved stored
	readable, err := readStored(tracker.path, &saved)
	if err != nil {
		return nil, err
	}
	if !readable {
		return tracker, os.Rename(tracker.path, filepath.Join(dir, unreadableName))
	}
	tracker.buckets, tracker.hours, tracker.days = saved.Buckets, saved.Hours, saved.Days
	if len(tracker.hours) == 0 {
		tracker.hours = hoursOf(saved.Buckets)
	}
	timePeaksFromBuckets(tracker.days, saved.Buckets)
	if savedToday := len(saved.Days) > 0 && saved.Days[len(saved.Days)-1].Date == dayOf(now()); savedToday {
		tracker.todayPlayers = setOf(saved.TodayPlayers)
		for platform, players := range saved.TodayPlatformPlayers {
			tracker.todayPlatformPlayers[platform] = setOf(players)
		}
	}
	return tracker, nil
}

func readStored(path string, into any) (readable bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return json.Unmarshal(data, into) == nil, nil
}

func setOf(players []string) playerSet {
	set := make(playerSet, len(players))
	for _, player := range players {
		set[player] = struct{}{}
	}
	return set
}

func sortedPlayers(set playerSet) []string {
	return slices.Sorted(maps.Keys(set))
}

func dayOf(moment time.Time) string {
	return moment.UTC().Format(dayLayout)
}

func startOf(unix int64, length time.Duration) int64 {
	return time.Unix(unix, 0).Truncate(length).Unix()
}

func hoursOf(buckets []Bucket) []Bucket {
	hours := []Bucket{}
	for _, bucket := range buckets {
		hours = keepPeak(hours, startOf(bucket.Start, HourLength), bucket.Peak, HoursKept)
	}
	return hours
}

func timePeaksFromBuckets(days []Day, buckets []Bucket) {
	for index := range days {
		day := &days[index]
		if day.PeakOnlineAt != 0 || day.PeakOnline == 0 {
			continue
		}
		for _, bucket := range buckets {
			if bucket.Peak == day.PeakOnline && dayOf(time.Unix(bucket.Start, 0)) == day.Date {
				day.PeakOnlineAt = bucket.Start
				break
			}
		}
	}
}

func recordsOf(days []Day) Records {
	var records Records
	if len(days) > 0 {
		records.Since = days[0].Date
	}
	beat := func(record *Record, count int, day Day, at int64) {
		if count > record.Count {
			*record = Record{Count: count, Date: day.Date, At: at}
		}
	}
	for _, day := range days {
		beat(&records.PeakOnline, day.PeakOnline, day, day.PeakOnlineAt)
		beat(&records.MostPlayers, day.Players, day, 0)
		beat(&records.MostSignups, day.Signups, day, 0)
	}
	return records
}

func (t *Tracker) Seen(playerID string, client Client) {
	now := t.now()
	t.mutex.Lock()
	defer t.mutex.Unlock()
	previous, seenBefore := t.seen[playerID]
	t.seen[playerID] = sighting{client: client, at: now}
	today := t.todayLocked(now)
	t.todayPlayers[playerID] = struct{}{}
	today.Players = len(t.todayPlayers)
	continued := seenBefore && previous.client.platform() == client.platform() && now.Sub(previous.at) < PlayGap
	var playedSince int64
	if continued {
		playedSince = now.Unix() - previous.at.Unix()
	}
	t.playLocked(playerID, client.platform(), now, continued, playedSince, today)
}

func (t *Tracker) playLocked(playerID, platform string, now time.Time, continued bool, seconds int64, today *Day) {
	players := t.todayPlatformPlayers[platform]
	if players == nil {
		players = playerSet{}
		t.todayPlatformPlayers[platform] = players
	}
	players[playerID] = struct{}{}
	if today.Platforms == nil {
		today.Platforms = map[string]PlatformDay{}
	}
	day := today.Platforms[platform]
	day.Players = len(players)
	day.PlaySeconds += seconds
	today.Platforms[platform] = day
	plays := t.played[playerID]
	if plays == nil {
		plays = map[string]Play{}
		t.played[playerID] = plays
	}
	play := plays[platform]
	if play.FirstAt == 0 {
		play.FirstAt = now.Unix()
	}
	if !continued {
		play.Sessions++
	}
	play.Seconds += seconds
	play.LastAt = now.Unix()
	plays[platform] = play
	t.playChanged = true
}

func (t *Tracker) Played() map[string]map[string]Play {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	played := make(map[string]map[string]Play, len(t.played))
	for player, plays := range t.played {
		played[player] = maps.Clone(plays)
	}
	return played
}

func (t *Tracker) Forget(playerIDs ...string) {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	for _, player := range playerIDs {
		if _, known := t.played[player]; known {
			delete(t.played, player)
			t.playChanged = true
		}
		delete(t.seen, player)
	}
}

func (t *Tracker) SignedUp() {
	now := t.now()
	t.mutex.Lock()
	defer t.mutex.Unlock()
	t.todayLocked(now).Signups++
}

func (t *Tracker) Sightings() []Presence {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	sightings := make([]Presence, 0, len(t.seen))
	for player, last := range t.seen {
		sightings = append(sightings, Presence{
			PlayerID: player, Client: last.client.Build, Platform: last.client.platform(), LastSeen: last.at.Unix(),
		})
	}
	slices.SortFunc(sightings, func(a, b Presence) int {
		return cmp.Or(cmp.Compare(b.LastSeen, a.LastSeen), cmp.Compare(a.PlayerID, b.PlayerID))
	})
	return sightings
}

func (t *Tracker) Online() []Presence {
	now := t.now()
	return slices.DeleteFunc(t.Sightings(), func(p Presence) bool { return !p.OnlineAt(now) })
}

func (t *Tracker) Today() Day {
	now := t.now()
	t.mutex.Lock()
	defer t.mutex.Unlock()
	return t.todayLocked(now).detached()
}

func (t *Tracker) History() History {
	now := t.now()
	t.mutex.Lock()
	defer t.mutex.Unlock()
	t.todayLocked(now)
	days := make([]Day, len(t.days))
	for i, day := range t.days {
		days[i] = day.detached()
	}
	return History{
		Buckets: append([]Bucket{}, t.buckets...), Hours: append([]Bucket{}, t.hours...),
		Days: days, Records: recordsOf(t.days),
	}
}

func (t *Tracker) Sample() error {
	now := t.now()
	t.mutex.Lock()
	defer t.mutex.Unlock()
	online := 0
	for player, last := range t.seen {
		switch idle := now.Sub(last.at); {
		case idle < OnlineWindow:
			online++
		case idle >= SightingsKept:
			delete(t.seen, player)
		}
	}
	t.recordLocked(now, online)
	today := t.todayLocked(now)
	if online > today.PeakOnline {
		today.PeakOnline, today.PeakOnlineAt = online, now.Unix()
	}
	today.Samples++
	today.OnlineSum += int64(online)
	return t.saveLocked()
}

func keepPeak(series []Bucket, start int64, online, kept int) []Bucket {
	if last := len(series) - 1; last >= 0 && series[last].Start == start {
		series[last].Peak = max(series[last].Peak, online)
		return series
	}
	series = append(series, Bucket{Start: start, Peak: online})
	if extra := len(series) - kept; extra > 0 {
		series = slices.Clone(series[extra:])
	}
	return series
}

func (t *Tracker) recordLocked(now time.Time, online int) {
	t.buckets = keepPeak(t.buckets, now.Truncate(BucketLength).Unix(), online, BucketsKept)
	t.hours = keepPeak(t.hours, now.Truncate(HourLength).Unix(), online, HoursKept)
}

func (t *Tracker) todayLocked(now time.Time) *Day {
	date := dayOf(now)
	if len(t.days) == 0 || t.days[len(t.days)-1].Date != date {
		t.days = append(t.days, Day{Date: date})
		t.todayPlayers = playerSet{}
		t.todayPlatformPlayers = map[string]playerSet{}
	}
	return &t.days[len(t.days)-1]
}

func (t *Tracker) saveLocked() error {
	if t.path == "" {
		return nil
	}
	if t.playChanged {
		if err := writeStored(t.playPath, storedPlay{Players: t.played}); err != nil {
			return err
		}
		t.playChanged = false
	}
	platformPlayers := make(map[string][]string, len(t.todayPlatformPlayers))
	for platform, players := range t.todayPlatformPlayers {
		platformPlayers[platform] = sortedPlayers(players)
	}
	return writeStored(t.path, stored{
		Buckets: t.buckets, Hours: t.hours, Days: t.days, TodayPlayers: sortedPlayers(t.todayPlayers),
		TodayPlatformPlayers: platformPlayers,
	})
}

func writeStored(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(temporary, path); err != nil {
		os.Remove(temporary)
		return err
	}
	return nil
}
