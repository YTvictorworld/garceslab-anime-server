package sqlite

// OnSecretsMergedForTests sets the function a save of the app settings calls right after it merged
// the stored secrets into what it saves (nil: none). Only tests use it, before any save runs.
func (db *Store) OnSecretsMergedForTests(f func()) { db.testHookMerged = f }
