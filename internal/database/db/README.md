# db

The app database (`seanime.db`) as the legacy code (`core.App` and the code it builds) uses it:
`Database`, without GORM.

Since refactor step S-19 (c):

- each table's code is in the `infrastructure/` of the module that owns the table
  (`internal/archtest/table_owners.txt`); `Database` has their methods through the modules' parts
  (`Parts`, `parts.go`), so the legacy code calls the same methods as before;
- `internal/host/seanimedb` opens the file, runs its migrations (each module registers its tables)
  and builds the `Database` with `New`;
- what stays here holds no storage code: the parts' interfaces, the cleanup at startup (it calls
  the owners' trims), the deprecated `CurrSettings` bridge and `IsRecordNotFound`.

### Do not

- Do not add table code or models here: they go to the owner module's `infrastructure/`.
