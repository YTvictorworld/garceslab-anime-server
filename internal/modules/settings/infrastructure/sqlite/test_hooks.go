package sqlite

// OnSecretsMergedForTests sets the function a save of the app settings calls right after it merged
// the stored secrets into what it saves (nil: none). Only tests use it, before any save runs.
func (db *Store) OnSecretsMergedForTests(f func()) { db.testHookMerged = f }

// OnThemeReadForTests sets the function GetTheme calls after it read the theme from the database,
// right before it caches it (nil: none). Only tests use it, before any read runs.
func (db *Store) OnThemeReadForTests(f func()) { db.testHookThemeRead = f }

// OnThemeCopyBuiltForTests sets the function GetThemeCopy calls after it built the copy, right
// before it caches it (nil: none). Only tests use it, before any read runs.
func (db *Store) OnThemeCopyBuiltForTests(f func()) { db.testHookThemeCopyBuilt = f }

// ForgetThemeCacheForTests empties the theme caches, as a restart of the server does: the next
// read loads the theme from the database.
func (db *Store) ForgetThemeCacheForTests() {
	db.themeCache.Store(nil)
	db.themeCopyCache.Store(nil)
}

// OnThemeSavedForTests sets the function UpsertTheme calls after it wrote the database, right
// before it updates the caches (nil: none). Only tests use it, before any save runs.
func (db *Store) OnThemeSavedForTests(f func()) { db.testHookThemeSaved = f }
