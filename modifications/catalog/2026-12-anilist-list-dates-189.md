# List dates known only by year or month no longer show the day before (#189)

Date: 2026-12
Files: `internal/modules/catalog/contracts/anilist/collection_helper.go`, `internal/modules/catalog/contracts/anilist/helpers_characterization_test.go`, `docs/development/testing.md`

## 2026-12 (list dates known only by year or month, #189)

- **AniList date helper** (`fuzzyDateToString` in `collection_helper.go`, used by
  `FuzzyDateToString`, `ToEntryStartDate` and `ToEntryCompletionDate`): Seanime passed a missing
  month or day as 0 to `time.Date`, which rolls back to the previous month or day, so a start or
  completion date of "2020" became 30 November 2019 and "March 2024" became 29 February 2024. A
  missing (or 0) month is now January and a missing (or 0) day the 1st. Dates without a year are
  still empty. Regression test: `TestCharFuzzyDates`. See `../../docs/development/testing.md`.
