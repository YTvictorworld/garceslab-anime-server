// Package lists is the contract of the per-profile anime lists: each profile's list entries,
// custom lists, favourites, activity log and recently watched (the tables list_entries,
// custom_lists, custom_list_items, favourites and activity_log of profiles.db, owned by the
// library module), and the list imports and exports.
//
// Legacy code (core, handlers, the profile export) uses the lists only through this package:
// Lists is the platform installed behind the app's AniList platform (every call goes to the list
// of the profile in the context), and Lists.For gives one profile's ProfileList. The
// implementation is the module's infrastructure (localplatform, router, importer); internal/host
// passes its constructor (library.NewProfileLists). Refactor step S-17d. The TypeScript names of
// these types have no prefix, as when they were in internal/profiles/localplatform.
package lists
