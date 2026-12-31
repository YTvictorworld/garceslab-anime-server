// Package sqlite is the profiles module's profile manager on profiles.db (the profiles,
// profiles_meta, profile_devices and profile_audit tables): the profiles, their PINs, the session
// tokens and the devices that use them. It implements the contract's Service. internal/host opens
// profiles.db and passes the handle to New.
package sqlite

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"seanime/internal/modules/profiles/application"
	"seanime/internal/modules/profiles/application/avatars"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/shared/sqlitex"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

const (
	metaTokenSecret = "token_secret"
	purgeInterval   = 6 * time.Hour
	deviceTouchGap  = time.Minute
)

type Options struct {
	// Avatars is the avatar catalog (required: avatar ids are checked against it).
	Avatars *avatars.Catalog
	// Enforce makes the middleware reject user-data routes without a profile.
	Enforce bool
	// TokenTTL is the session length, capped at MaxTokenTTL. Zero = MaxTokenTTL.
	TokenTTL time.Duration
	Logger   *zerolog.Logger
	// Now is the clock (tests).
	Now func() time.Time
}

// Service is the profile manager.
type Service struct {
	db       *gorm.DB
	avatars  *avatars.Catalog
	signer   tokenSigner
	enforce  bool
	tokenTTL time.Duration
	logger   *zerolog.Logger
	now      func() time.Time

	touchMu   sync.Mutex
	lastTouch map[string]time.Time // clientID + "\x00" + profileID -> last profile_devices write
	lastSweep time.Time            // last sweep of lastTouch (device_cleanup.go)

	stopPurge chan struct{}
	stopOnce  sync.Once

	lane *application.PlaybackLane

	// pinSessionMu guards pinSessions: when each device last entered each profile with its PIN
	// (clientID + "\x00" + profileID), for a PIN change without the old PIN (ChangePin). Kept in
	// memory only: after a restart the old PIN is asked again.
	pinSessionMu sync.Mutex
	pinSessions  map[string]time.Time

	// colorRe matches a profile color, "#rgb" or "#rrggbb" (compiled once, in New).
	colorRe *regexp.Regexp
}

var _ profiles.Service = (*Service)(nil)

// New builds the service on profiles.db (opened, with its schema, by internal/host).
func New(db *sqlitex.DB, opts Options) (*Service, error) {
	if opts.Avatars == nil {
		return nil, errors.New("profiles: no avatar catalog")
	}
	logger := opts.Logger
	if logger == nil {
		l := zerolog.Nop()
		logger = &l
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	ttl := opts.TokenTTL
	if ttl <= 0 || ttl > MaxTokenTTL {
		ttl = MaxTokenTTL
	}

	s := &Service{
		db:          db.Gorm(),
		avatars:     opts.Avatars,
		enforce:     opts.Enforce,
		tokenTTL:    ttl,
		logger:      logger,
		now:         now,
		lastTouch:   map[string]time.Time{},
		stopPurge:   make(chan struct{}),
		lane:        application.NewPlaybackLaneAt(now),
		pinSessions: map[string]time.Time{},
		colorRe:     regexp.MustCompile(colorPattern),
	}

	secret, err := s.loadOrCreateSecret()
	if err != nil {
		return nil, err
	}
	s.signer = tokenSigner{secret: secret}
	return s, nil
}

// loadOrCreateSecret returns the HMAC secret for profile tokens, generating it on first run.
func (s *Service) loadOrCreateSecret() ([]byte, error) {
	var value string
	err := s.db.Raw("SELECT value FROM profiles_meta WHERE key = ?", metaTokenSecret).Scan(&value).Error
	if err != nil {
		return nil, fmt.Errorf("profiles: read token secret: %w", err)
	}
	if value == "" {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return nil, err
		}
		value = hex.EncodeToString(buf)
		// INSERT OR IGNORE + re-read keeps this safe if two processes race on first run.
		if err := s.db.Exec("INSERT OR IGNORE INTO profiles_meta (key, value) VALUES (?, ?)", metaTokenSecret, value).Error; err != nil {
			return nil, fmt.Errorf("profiles: store token secret: %w", err)
		}
		if err := s.db.Raw("SELECT value FROM profiles_meta WHERE key = ?", metaTokenSecret).Scan(&value).Error; err != nil {
			return nil, err
		}
	}
	return hex.DecodeString(value)
}

func (s *Service) Enforced() bool { return s.enforce }

// ActiveProfileIDs returns the ids of the profiles that aren't in the trash, in id order. The
// per-profile lists ask for them to merge every profile's list (refactor step S-17d: the query
// moved here from the lists' router, which may not read the profiles table).
func (s *Service) ActiveProfileIDs(ctx context.Context) ([]int64, error) {
	var ids []int64
	err := s.db.WithContext(ctx).Raw("SELECT id FROM profiles WHERE deleted_at IS NULL ORDER BY id").Scan(&ids).Error
	return ids, err
}

// Lane returns the (phase 1, single) playback lane.
func (s *Service) Lane() *application.PlaybackLane { return s.lane }

// SetEnforced toggles enforcement at runtime (tests, future settings).
func (s *Service) SetEnforced(v bool) { s.enforce = v }

// Close stops the purge loop. The database is internal/host's: it closes it.
func (s *Service) Close() error {
	s.stopOnce.Do(func() { close(s.stopPurge) })
	return nil
}

// Status returns the profiles block of /api/v1/status.
func (s *Service) Status(ctx context.Context) ProfilesStatus {
	needsSetup, err := s.NeedsSetup(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("profiles: count profiles")
	}
	return ProfilesStatus{Enabled: true, NeedsSetup: needsSetup, MaxLanes: MaxLanes, Enforced: s.enforce}
}

// NeedsSetup reports whether there is no active (non-deleted) profile.
func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&profileRow{}).Where("deleted_at IS NULL").Count(&n).Error
	return n == 0, err
}

//----------------------------------------------------------------------------------------------------------------------
// CRUD
//----------------------------------------------------------------------------------------------------------------------

// List returns the active profiles (and the trash if includeDeleted) for the selector.
func (s *Service) List(ctx context.Context, includeDeleted bool) ([]*Profile, error) {
	var rows []*profileRow
	q := s.db.WithContext(ctx).Order("sort_order ASC, id ASC")
	if !includeDeleted {
		q = q.Where("deleted_at IS NULL")
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, nil
	}
	list := make([]*Profile, 0, len(rows))
	for _, r := range rows {
		list = append(list, s.fill(r.toProfile()))
	}
	return list, nil
}

// Get returns a profile, including deleted ones.
func (s *Service) Get(ctx context.Context, id int64) (*Profile, error) {
	var row profileRow
	err := s.db.WithContext(ctx).Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.fill(row.toProfile()), nil
}

// fill sets the computed fields.
func (s *Service) fill(p *Profile) *Profile {
	if p == nil {
		return nil
	}
	p.HasPin = p.PinHash != nil && *p.PinHash != ""
	if a := s.avatars.Resolve(p.AvatarID); a != nil {
		p.AvatarURL = a.URL
	}
	return p
}

// colorPattern is a profile color: "#rgb" or "#rrggbb" (Service.colorRe).
const colorPattern = `^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`

func validScoreFormat(v string) bool {
	switch v {
	case "POINT_100", "POINT_10_DECIMAL", "POINT_10", "POINT_5", "POINT_3":
		return true
	}
	return false
}

func validTitleLanguage(v string) bool {
	switch v {
	case "ROMAJI", "ENGLISH", "NATIVE":
		return true
	}
	return false
}

func normalizeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	if n == 0 || n > MaxNameLength || !utf8.ValidString(name) {
		return "", ErrInvalidName
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", ErrInvalidName
		}
	}
	return name, nil
}

func (s *Service) normalizeColor(c *string) (*string, error) {
	if c == nil {
		return nil, nil
	}
	v := strings.TrimSpace(*c)
	if v == "" {
		return nil, nil
	}
	if !s.colorRe.MatchString(v) {
		return nil, ErrInvalidColor
	}
	return &v, nil
}

// nameTaken checks case-insensitive uniqueness (the column is COLLATE NOCASE; deleted
// profiles still hold their name until purged).
func nameTaken(tx *gorm.DB, name string, exceptID int64) (bool, error) {
	var n int64
	err := tx.Model(&profileRow{}).Where("name = ? COLLATE NOCASE AND id <> ?", name, exceptID).Count(&n).Error
	return n > 0, err
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// Create adds a profile. Avatars must exist in the bundled catalog.
func (s *Service) Create(ctx context.Context, in CreateInput) (*Profile, error) {
	name, err := normalizeName(in.Name)
	if err != nil {
		return nil, err
	}
	if !s.avatars.Exists(in.AvatarID) {
		return nil, ErrInvalidAvatar
	}
	color, err := s.normalizeColor(in.Color)
	if err != nil {
		return nil, err
	}
	var pinHash *string
	if in.Pin != nil && *in.Pin != "" {
		if err := ValidatePinFormat(*in.Pin); err != nil {
			return nil, err
		}
		h, err := HashPin(*in.Pin)
		if err != nil {
			return nil, err
		}
		pinHash = &h
	}

	now := s.now().Unix()
	p := &Profile{
		Name:          name,
		AvatarID:      in.AvatarID,
		Color:         color,
		PinHash:       pinHash,
		TokenVersion:  1,
		ScoreFormat:   "POINT_10_DECIMAL",
		TitleLanguage: "ROMAJI",
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if taken, err := nameTaken(tx, name, 0); err != nil {
			return err
		} else if taken {
			return ErrNameTaken
		}
		var maxOrder *int
		if err := tx.Model(&profileRow{}).Select("MAX(sort_order)").Scan(&maxOrder).Error; err != nil {
			return err
		}
		if maxOrder != nil {
			p.SortOrder = *maxOrder + 1
		}
		row := profileRowOf(p)
		if err := tx.Create(row).Error; err != nil {
			if isUniqueViolation(err) {
				return ErrNameTaken
			}
			return err
		}
		p.ID = row.ID
		if err := s.audit(ctx, tx, p, AuditCreate); err != nil {
			return err
		}
		if pinHash != nil {
			return s.audit(ctx, tx, p, AuditPinSet)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.fill(p), nil
}

// Update edits the profile fields present in the input.
func (s *Service) Update(ctx context.Context, id int64, in UpdateInput) (*Profile, error) {
	updates := map[string]any{}
	if in.Name != nil {
		name, err := normalizeName(*in.Name)
		if err != nil {
			return nil, err
		}
		updates["name"] = name
	}
	if in.AvatarID != nil {
		if !s.avatars.Exists(*in.AvatarID) {
			return nil, ErrInvalidAvatar
		}
		updates["avatar_id"] = *in.AvatarID
	}
	if in.Color != nil {
		c, err := s.normalizeColor(in.Color)
		if err != nil {
			return nil, err
		}
		updates["color"] = c
	}
	if in.SortOrder != nil {
		updates["sort_order"] = *in.SortOrder
	}
	if in.ScoreFormat != nil {
		if !validScoreFormat(*in.ScoreFormat) {
			return nil, ErrInvalidField
		}
		updates["score_format"] = *in.ScoreFormat
	}
	if in.TitleLanguage != nil {
		if !validTitleLanguage(*in.TitleLanguage) {
			return nil, ErrInvalidField
		}
		updates["title_language"] = *in.TitleLanguage
	}

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := getTx(tx, id)
		if err != nil {
			return err
		}
		if p.IsDeleted() {
			return ErrDeleted
		}
		if len(updates) == 0 {
			return nil
		}
		if name, ok := updates["name"].(string); ok {
			if taken, err := nameTaken(tx, name, id); err != nil {
				return err
			} else if taken {
				return ErrNameTaken
			}
		}
		renamed, changed := describeUpdate(p, updates)
		updates["updated_at"] = s.now().Unix()
		if err := tx.Model(&profileRow{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			if isUniqueViolation(err) {
				return ErrNameTaken
			}
			return err
		}
		if renamed != "" {
			if err := s.auditDetail(ctx, tx, p, AuditRename, renamed); err != nil {
				return err
			}
		}
		if changed != "" {
			return s.auditDetail(ctx, tx, p, AuditUpdate, changed)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// Delete moves a profile to the trash. Its sessions are invalidated; its data stays
// until the purge (TrashRetention).
func (s *Service) Delete(ctx context.Context, id int64) error {
	defer s.lane.ForgetProfile(id)
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := getTx(tx, id)
		if err != nil {
			return err
		}
		if p.IsDeleted() {
			return nil
		}
		now := s.now().Unix()
		if err := tx.Model(&profileRow{}).Where("id = ?", id).Updates(map[string]any{
			"deleted_at":    now,
			"updated_at":    now,
			"token_version": gorm.Expr("token_version + 1"),
		}).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM profile_devices WHERE profile_id = ?", id).Error; err != nil {
			return err
		}
		return s.audit(ctx, tx, p, AuditDelete)
	})
}

// Restore takes a profile out of the trash.
func (s *Service) Restore(ctx context.Context, id int64) (*Profile, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := getTx(tx, id)
		if err != nil {
			return err
		}
		if !p.IsDeleted() {
			return ErrNotDeleted
		}
		if err := tx.Model(&profileRow{}).Where("id = ?", id).Updates(map[string]any{
			"deleted_at": nil,
			"updated_at": s.now().Unix(),
		}).Error; err != nil {
			return err
		}
		return s.audit(ctx, tx, p, AuditRestore)
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// PurgeDeleted permanently removes profiles deleted more than `retention` ago. The
// foreign keys cascade the delete to all their data. Returns the purged count.
func (s *Service) PurgeDeleted(ctx context.Context, retention time.Duration) (int, error) {
	cutoff := s.now().Add(-retention).Unix()
	var victims []*profileRow
	if err := s.db.WithContext(ctx).Where("deleted_at IS NOT NULL AND deleted_at <= ?", cutoff).Find(&victims).Error; err != nil {
		return 0, err
	}
	purged := 0
	for _, row := range victims {
		p := row.toProfile()
		err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := s.audit(ctx, tx, p, AuditPurge); err != nil {
				return err
			}
			return tx.Exec("DELETE FROM profiles WHERE id = ?", p.ID).Error
		})
		if err != nil {
			return purged, err
		}
		purged++
		s.logger.Info().Int64("profileId", p.ID).Str("name", p.Name).Msg("profiles: Purged deleted profile")
	}
	return purged, nil
}

// StartPurgeLoop purges expired trash and idle devices now and every few hours until Close.
func (s *Service) StartPurgeLoop() {
	go func() {
		run := func() {
			if _, err := s.PurgeDeleted(context.Background(), TrashRetention); err != nil {
				s.logger.Error().Err(err).Msg("profiles: Purge failed")
			}
			// Garceslab Anime (#397): the devices not seen for DeviceRetention (device_cleanup.go).
			if _, err := s.PurgeIdleDevices(context.Background(), DeviceRetention); err != nil {
				s.logger.Error().Err(err).Msg("profiles: Device purge failed")
			}
		}
		run()
		t := time.NewTicker(purgeInterval)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				run()
			case <-s.stopPurge:
				return
			}
		}
	}()
}

// AuditLog returns the latest audit entries, newest first.
func (s *Service) AuditLog(ctx context.Context, limit int) ([]*ProfileAuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var rows []*auditRow
	err := s.db.WithContext(ctx).Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error
	if rows == nil {
		return nil, err
	}
	list := make([]*ProfileAuditEntry, 0, len(rows))
	for _, r := range rows {
		list = append(list, r.toEntry())
	}
	return list, err
}

func (s *Service) audit(ctx context.Context, tx *gorm.DB, target *Profile, action string) error {
	return s.auditDetail(ctx, tx, target, action, "")
}

// auditDetail writes one profile_audit row. The actor is the request's profile
// (none for the purge loop or requests without a profile).
func (s *Service) auditDetail(ctx context.Context, tx *gorm.DB, target *Profile, action, detail string) error {
	e := &auditRow{
		TargetProfileID: target.ID,
		TargetName:      target.Name,
		Action:          action,
		CreatedAt:       s.now().Unix(),
	}
	if detail = strings.TrimSpace(detail); detail != "" {
		if utf8.RuneCountInString(detail) > MaxAuditDetail {
			detail = string([]rune(detail)[:MaxAuditDetail-1]) + "…"
		}
		e.Detail = &detail
	}
	if actor := profiles.IDFromContext(ctx); actor != 0 {
		e.ActorProfileID = &actor
	}
	return tx.Create(e).Error
}

// RecordAudit adds an entry for something done to a profile outside this
// service (imports, exports). A failure is logged, never returned: the audit
// log must not break the action itself.
func (s *Service) RecordAudit(ctx context.Context, target *Profile, action, detail string) {
	if target == nil {
		return
	}
	if err := s.auditDetail(ctx, s.db.WithContext(ctx), target, action, detail); err != nil {
		s.logger.Warn().Err(err).Str("action", action).Int64("profileId", target.ID).Msg("profiles: Could not write the audit log")
	}
}

// describeUpdate returns the audit details of an update: "Old → New" when the
// name changes and the list of the other fields that really change.
func describeUpdate(p *Profile, updates map[string]any) (renamed, changed string) {
	if name, ok := updates["name"].(string); ok && name != p.Name {
		renamed = fmt.Sprintf("%s → %s", p.Name, name)
	}
	var fields []string
	if v, ok := updates["avatar_id"].(string); ok && v != p.AvatarID {
		fields = append(fields, "avatar")
	}
	if v, ok := updates["color"]; ok {
		var next string
		switch c := v.(type) {
		case *string:
			if c != nil {
				next = *c
			}
		case string:
			next = c
		}
		prev := ""
		if p.Color != nil {
			prev = *p.Color
		}
		if next != prev {
			fields = append(fields, "colour")
		}
	}
	if v, ok := updates["sort_order"].(int); ok && v != p.SortOrder {
		fields = append(fields, "order")
	}
	if v, ok := updates["score_format"].(string); ok && v != p.ScoreFormat {
		fields = append(fields, "score format")
	}
	if v, ok := updates["title_language"].(string); ok && v != p.TitleLanguage {
		fields = append(fields, "title language")
	}
	return renamed, strings.Join(fields, ", ")
}

func getTx(tx *gorm.DB, id int64) (*Profile, error) {
	var row profileRow
	err := tx.Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return row.toProfile(), err
}

//----------------------------------------------------------------------------------------------------------------------
// PIN
//----------------------------------------------------------------------------------------------------------------------

// SetPin sets, changes (pin != nil) or removes (pin == nil or "") the PIN. Any change
// increments token_version, which closes the profile's open sessions.
func (s *Service) SetPin(ctx context.Context, id int64, pin *string) error {
	var newHash *string
	if pin != nil && *pin != "" {
		if err := ValidatePinFormat(*pin); err != nil {
			return err
		}
		h, err := HashPin(*pin)
		if err != nil {
			return err
		}
		newHash = &h
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := getTx(tx, id)
		if err != nil {
			return err
		}
		if p.IsDeleted() {
			return ErrDeleted
		}
		hadPin := p.PinHash != nil && *p.PinHash != ""
		if !hadPin && newHash == nil {
			return nil // nothing to remove
		}
		if err := tx.Model(&profileRow{}).Where("id = ?", id).Updates(map[string]any{
			"pin_hash":         newHash,
			"pin_failed":       0,
			"pin_locked_until": nil,
			"token_version":    gorm.Expr("token_version + 1"),
			"updated_at":       s.now().Unix(),
		}).Error; err != nil {
			return err
		}
		action := AuditPinChange
		switch {
		case newHash == nil:
			action = AuditPinRemove
		case !hadPin:
			action = AuditPinSet
		}
		return s.audit(ctx, tx, p, action)
	})
}

// ChangePin is a profile's own PIN change (see the contract).
func (s *Service) ChangePin(ctx context.Context, id int64, in ChangePinInput) error {
	if in.NewPin != nil && *in.NewPin != "" {
		if err := ValidatePinFormat(*in.NewPin); err != nil {
			return err
		}
	}
	p, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if p.IsDeleted() {
		return ErrDeleted
	}
	if p.PinHash != nil && *p.PinHash != "" {
		switch {
		case in.CurrentPin != "":
			if err := s.checkPin(ctx, p, in.CurrentPin); err != nil {
				return err
			}
		case !s.recentPinSession(strings.TrimSpace(in.ClientID), id):
			return ErrPinRequired
		}
	}
	if err := s.SetPin(ctx, id, in.NewPin); err != nil {
		return err
	}
	s.forgetPinSessions(id)
	return nil
}

func pinSessionKey(clientID string, profileID int64) string {
	return clientID + "\x00" + strconv.FormatInt(profileID, 10)
}

// rememberPinSession records that clientID entered profileID with its PIN now, and forgets the
// entries too old to count.
func (s *Service) rememberPinSession(clientID string, profileID int64) {
	now := s.now()
	s.pinSessionMu.Lock()
	defer s.pinSessionMu.Unlock()
	for k, t := range s.pinSessions {
		if now.Sub(t) >= RecentPinSession {
			delete(s.pinSessions, k)
		}
	}
	s.pinSessions[pinSessionKey(clientID, profileID)] = now
}

// recentPinSession reports whether clientID entered profileID with its PIN less than
// RecentPinSession ago.
func (s *Service) recentPinSession(clientID string, profileID int64) bool {
	if clientID == "" {
		return false
	}
	s.pinSessionMu.Lock()
	defer s.pinSessionMu.Unlock()
	t, ok := s.pinSessions[pinSessionKey(clientID, profileID)]
	return ok && s.now().Sub(t) < RecentPinSession
}

// forgetPinSessions drops a profile's entries (its PIN changed: its sessions are closed).
func (s *Service) forgetPinSessions(profileID int64) {
	suffix := "\x00" + strconv.FormatInt(profileID, 10)
	s.pinSessionMu.Lock()
	defer s.pinSessionMu.Unlock()
	for k := range s.pinSessions {
		if strings.HasSuffix(k, suffix) {
			delete(s.pinSessions, k)
		}
	}
}

// checkPin verifies the PIN with lockout. Profiles without PIN always pass.
func (s *Service) checkPin(ctx context.Context, p *Profile, pin string) error {
	if p.PinHash == nil || *p.PinHash == "" {
		return nil
	}
	now := s.now().Unix()
	if p.PinLockedUntil != nil && *p.PinLockedUntil > now {
		return &PinLockedError{Until: *p.PinLockedUntil}
	}
	if pin == "" {
		return ErrPinRequired
	}
	if VerifyPin(pin, *p.PinHash) {
		if p.PinFailed != 0 || p.PinLockedUntil != nil {
			return s.db.WithContext(ctx).Model(&profileRow{}).Where("id = ?", p.ID).
				Updates(map[string]any{"pin_failed": 0, "pin_locked_until": nil}).Error
		}
		return nil
	}

	var lockedUntil *int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE profiles SET pin_failed = pin_failed + 1 WHERE id = ?", p.ID).Error; err != nil {
			return err
		}
		var failed int
		if err := tx.Raw("SELECT pin_failed FROM profiles WHERE id = ?", p.ID).Scan(&failed).Error; err != nil {
			return err
		}
		if failed >= MaxPinFailures {
			until := s.now().Add(PinLockDuration).Unix()
			lockedUntil = &until
			return tx.Exec("UPDATE profiles SET pin_failed = 0, pin_locked_until = ? WHERE id = ?", until, p.ID).Error
		}
		return nil
	})
	if err != nil {
		return err
	}
	if lockedUntil != nil {
		s.logger.Warn().Int64("profileId", p.ID).Msg("profiles: PIN locked after too many failures")
		return &PinLockedError{Until: *lockedUntil}
	}
	return ErrWrongPin
}

//----------------------------------------------------------------------------------------------------------------------
// Sessions
//----------------------------------------------------------------------------------------------------------------------

// Select checks the PIN (if any) and issues a session token bound to clientID.
func (s *Service) Select(ctx context.Context, id int64, pin string, clientID, platform string) (*ProfileSession, error) {
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return nil, ErrNoClientID
	}
	p, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.IsDeleted() {
		return nil, ErrNotFound
	}
	if err := s.checkPin(ctx, p, pin); err != nil {
		return nil, err
	}
	if p.PinHash != nil && *p.PinHash != "" {
		s.rememberPinSession(clientID, id)
	}

	now := s.now()
	expiry := now.Add(s.tokenTTL).Unix()
	if err := s.db.WithContext(ctx).Model(&profileRow{}).Where("id = ?", id).Update("last_used_at", now.Unix()).Error; err != nil {
		return nil, err
	}
	s.touchDevice(ctx, clientID, id, platform, true)

	p, err = s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return &ProfileSession{
		ProfileToken: s.signer.sign(id, clientID, p.TokenVersion, expiry),
		ExpiresAt:    expiry,
		Profile:      p,
	}, nil
}

// Resolve validates a session token for clientID and returns its profile.
func (s *Service) Resolve(ctx context.Context, token, clientID string) (*Profile, error) {
	clientID = strings.TrimSpace(clientID)
	if token == "" || clientID == "" {
		return nil, ErrInvalidToken
	}
	id, expiry, err := s.signer.parse(token)
	if err != nil {
		return nil, err
	}
	p, err := s.Get(ctx, id)
	if err != nil || p.IsDeleted() {
		return nil, ErrInvalidToken
	}
	if err := s.signer.verify(token, id, clientID, p.TokenVersion, expiry, s.now()); err != nil {
		return nil, err
	}
	return p, nil
}

// Logout forgets the device <-> profile link of this client. The token itself is
// stateless; clients drop it and the cookie is cleared by the handler.
func (s *Service) Logout(ctx context.Context, clientID string) error {
	s.forgetTouchesOf(clientID)
	return s.db.WithContext(ctx).Exec("DELETE FROM profile_devices WHERE client_id = ?", clientID).Error
}

// TouchDevice records that clientID is using profileID (throttled).
func (s *Service) TouchDevice(ctx context.Context, clientID string, profileID int64, platform string) {
	s.touchDevice(ctx, clientID, profileID, platform, false)
}

func (s *Service) touchDevice(ctx context.Context, clientID string, profileID int64, platform string, force bool) {
	if clientID == "" || profileID == 0 {
		return
	}
	now := s.now()
	key := clientID + "\x00" + strconv.FormatInt(profileID, 10)
	s.touchMu.Lock()
	if last, ok := s.lastTouch[key]; ok && !force && now.Sub(last) < deviceTouchGap {
		s.touchMu.Unlock()
		return
	}
	s.lastTouch[key] = now
	s.sweepTouchesLocked(now)
	s.touchMu.Unlock()

	var plat *string
	if platform != "" {
		plat = &platform
	}
	err := s.db.WithContext(ctx).Exec(`INSERT INTO profile_devices (client_id, profile_id, platform, last_seen_at) VALUES (?, ?, ?, ?)
ON CONFLICT(client_id) DO UPDATE SET profile_id = excluded.profile_id, platform = COALESCE(excluded.platform, profile_devices.platform), last_seen_at = excluded.last_seen_at`,
		clientID, profileID, plat, now.Unix()).Error
	if err != nil {
		s.logger.Debug().Err(err).Msg("profiles: touch device")
	}
}

// DeviceProfile returns the profile id last selected on clientID (0 if none). For
// event routing only, never to skip the profile selector.
func (s *Service) DeviceProfile(ctx context.Context, clientID string) int64 {
	var id int64
	_ = s.db.WithContext(ctx).Raw("SELECT profile_id FROM profile_devices WHERE client_id = ?", clientID).Scan(&id).Error
	return id
}
