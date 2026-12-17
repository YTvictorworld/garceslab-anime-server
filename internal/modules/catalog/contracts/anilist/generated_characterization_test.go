package anilist

import (
	"bytes"
	"io"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/goccy/go-json"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCharGeneratedGettersAreNilSafe: the server reads AniList answers through the generated
// getters (entry.GetMedia().GetID(), ...) and relies on them returning the zero value on a
// nil pointer instead of panicking. This walks every generated type reachable from the
// answers of the client's operations and calls each generated Get* method on a nil pointer.
// (The hand-written helpers with a Get prefix live in other files and are not all nil-safe;
// they are locked in helpers_characterization_test.go.)
func TestCharGeneratedGettersAreNilSafe(t *testing.T) {
	roots := []any{
		AnimeCollection{}, AnimeCollectionTags{}, AnimeCollectionWithRelations{}, BaseAnimeByMalID{}, BaseAnimeByID{},
		SearchBaseAnimeByIds{}, CompleteAnimeByID{}, AnimeDetailsByID{}, ListAnime{}, ListAnimeAll{}, ListRecentAnime{},
		AnimeAiringSchedule{}, AnimeAiringScheduleRaw{}, UpdateMediaListEntry{}, UpdateMediaListEntryProgress{},
		DeleteEntry{}, UpdateMediaListEntryRepeat{}, MangaCollection{}, MangaCollectionTags{}, SearchBaseManga{},
		BaseMangaByID{}, MangaDetailsByID{}, ListManga{}, ListMangaAll{}, ViewerStats{}, StudioDetails{}, GetViewer{},
	}

	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(rt reflect.Type) {
		for rt.Kind() == reflect.Pointer || rt.Kind() == reflect.Slice {
			rt = rt.Elem()
		}
		if rt.Kind() != reflect.Struct || rt.PkgPath() != reflect.TypeOf(BaseAnime{}).PkgPath() || seen[rt] {
			return
		}
		seen[rt] = true
		for i := 0; i < rt.NumField(); i++ {
			walk(rt.Field(i).Type)
		}
	}
	for _, r := range roots {
		walk(reflect.TypeOf(r))
	}
	require.Greater(t, len(seen), 100, "the walk reaches the generated types")

	getters := 0
	for rt := range seen {
		nilPtr := reflect.Zero(reflect.PointerTo(rt))
		ptrType := nilPtr.Type()
		for i := 0; i < ptrType.NumMethod(); i++ {
			m := ptrType.Method(i)
			if !strings.HasPrefix(m.Name, "Get") || m.Type.NumIn() != 1 || m.Type.NumOut() != 1 {
				continue
			}
			file, _ := runtime.FuncForPC(m.Func.Pointer()).FileLine(m.Func.Pointer())
			if filepath.Base(file) != "client_gen.go" {
				continue
			}
			getters++
			name := rt.Name() + "." + m.Name
			var out []reflect.Value
			require.NotPanics(t, func() { out = m.Func.Call([]reflect.Value{nilPtr}) }, name)
			assert.True(t, isZeroOrPointerToZero(out[0]), "%s on nil returns the zero value", name)

			// On a zero value it returns the field's zero value too.
			zero := reflect.New(rt)
			require.NotPanics(t, func() { out = m.Func.Call([]reflect.Value{zero}) }, name)
			assert.True(t, isZeroOrPointerToZero(out[0]), "%s on an empty value returns the zero value", name)
		}
	}
	assert.Greater(t, getters, 500, "generated getters checked")
}

// isZeroOrPointerToZero: a getter of a non-pointer field returns a pointer to that field
// (e.g. the rankings' GetFormat returns &t.Format), so on nil it returns a pointer to an empty
// value, not nil.
func isZeroOrPointerToZero(v reflect.Value) bool {
	if v.IsZero() {
		return true
	}
	return v.Kind() == reflect.Pointer && v.Elem().IsZero()
}

type generatedEnum interface {
	~string
	IsValid() bool
	String() string
	MarshalGQL(io.Writer)
	MarshalJSON() ([]byte, error)
}

// checkEnum locks the wire format of a generated enum: every value is valid, prints and
// marshals as itself (GraphQL and JSON), and reads back; an unknown value is refused.
func checkEnum[T generatedEnum, PT interface {
	*T
	UnmarshalGQL(any) error
	UnmarshalJSON([]byte) error
}](t *testing.T, all []T) {
	t.Helper()
	require.NotEmpty(t, all)
	for _, v := range all {
		assert.True(t, v.IsValid(), string(v))
		assert.Equal(t, string(v), v.String())

		var buf bytes.Buffer
		v.MarshalGQL(&buf)
		assert.Equal(t, `"`+string(v)+`"`, buf.String())
		j, err := v.MarshalJSON()
		require.NoError(t, err)
		assert.Equal(t, `"`+string(v)+`"`, string(j))

		var back T
		require.NoError(t, PT(&back).UnmarshalGQL(string(v)))
		assert.Equal(t, v, back)
		var backJSON T
		require.NoError(t, PT(&backJSON).UnmarshalJSON(j))
		assert.Equal(t, v, backJSON)
		var viaStd T
		require.NoError(t, json.Unmarshal(j, &viaStd))
		assert.Equal(t, v, viaStd)
	}

	var bad T
	assert.False(t, T("NOT_A_VALUE").IsValid())
	assert.Error(t, PT(&bad).UnmarshalGQL("NOT_A_VALUE"))
	assert.Error(t, PT(&bad).UnmarshalGQL(42), "not a string")
	assert.Error(t, PT(&bad).UnmarshalJSON([]byte(`"NOT_A_VALUE"`)))
	assert.Error(t, PT(&bad).UnmarshalJSON([]byte(`42`)))
}

func TestCharGeneratedEnums(t *testing.T) {
	checkEnum(t, allActivitySort)
	checkEnum(t, allActivityType)
	checkEnum(t, allAiringSort)
	checkEnum(t, allCharacterRole)
	checkEnum(t, allCharacterSort)
	checkEnum(t, allExternalLinkMediaType)
	checkEnum(t, allExternalLinkType)
	checkEnum(t, allLikeableType)
	checkEnum(t, allMediaFormat)
	checkEnum(t, allMediaListSort)
	checkEnum(t, allMediaListStatus)
	checkEnum(t, allMediaRankType)
	checkEnum(t, allMediaRelation)
	checkEnum(t, allMediaSeason)
	checkEnum(t, allMediaSort)
	checkEnum(t, allMediaSource)
	checkEnum(t, allMediaStatus)
	checkEnum(t, allMediaTrendSort)
	checkEnum(t, allMediaType)
	checkEnum(t, allModActionType)
	checkEnum(t, allModRole)
	checkEnum(t, allNotificationType)
	checkEnum(t, allRecommendationRating)
	checkEnum(t, allRecommendationSort)
	checkEnum(t, allReviewRating)
	checkEnum(t, allReviewSort)
	checkEnum(t, allRevisionHistoryAction)
	checkEnum(t, allScoreFormat)
	checkEnum(t, allSiteTrendSort)
	checkEnum(t, allStaffLanguage)
	checkEnum(t, allStaffSort)
	checkEnum(t, allStudioSort)
	checkEnum(t, allSubmissionSort)
	checkEnum(t, allSubmissionStatus)
	checkEnum(t, allThreadCommentSort)
	checkEnum(t, allThreadSort)
	checkEnum(t, allUserSort)
	checkEnum(t, allUserStaffNameLanguage)
	checkEnum(t, allUserStatisticsSort)
	checkEnum(t, allUserTitleLanguage)
}
