package db

// SetTestHookDebridMerged sets the function a debrid settings save calls right after it merged the
// stored API key (for the tests of package db_test).
func SetTestHookDebridMerged(f func()) { testHookDebridMerged = f }
