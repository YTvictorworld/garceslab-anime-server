package anilist

// The values of every generated enum, for TestCharGeneratedEnums. models_gen.go used to have
// these lists (var AllMediaFormat = []MediaFormat{...}); scripts/anilist-gqlgen.sh strips them
// because nothing used them and a contracts package has no package-level variables. Copied from
// the last generated lists; add the values of a new enum here when the schema gains one.

var allActivitySort = []ActivitySort{
	ActivitySortID,
	ActivitySortIDDesc,
	ActivitySortPinned,
}

var allActivityType = []ActivityType{
	ActivityTypeText,
	ActivityTypeAnimeList,
	ActivityTypeMangaList,
	ActivityTypeMessage,
	ActivityTypeMediaList,
}

var allAiringSort = []AiringSort{
	AiringSortID,
	AiringSortIDDesc,
	AiringSortMediaID,
	AiringSortMediaIDDesc,
	AiringSortTime,
	AiringSortTimeDesc,
	AiringSortEpisode,
	AiringSortEpisodeDesc,
}

var allCharacterRole = []CharacterRole{
	CharacterRoleMain,
	CharacterRoleSupporting,
	CharacterRoleBackground,
}

var allCharacterSort = []CharacterSort{
	CharacterSortID,
	CharacterSortIDDesc,
	CharacterSortRole,
	CharacterSortRoleDesc,
	CharacterSortSearchMatch,
	CharacterSortFavourites,
	CharacterSortFavouritesDesc,
	CharacterSortRelevance,
}

var allExternalLinkMediaType = []ExternalLinkMediaType{
	ExternalLinkMediaTypeAnime,
	ExternalLinkMediaTypeManga,
	ExternalLinkMediaTypeStaff,
}

var allExternalLinkType = []ExternalLinkType{
	ExternalLinkTypeInfo,
	ExternalLinkTypeStreaming,
	ExternalLinkTypeSocial,
}

var allLikeableType = []LikeableType{
	LikeableTypeThread,
	LikeableTypeThreadComment,
	LikeableTypeActivity,
	LikeableTypeActivityReply,
}

var allMediaFormat = []MediaFormat{
	MediaFormatTv,
	MediaFormatTvShort,
	MediaFormatMovie,
	MediaFormatSpecial,
	MediaFormatOva,
	MediaFormatOna,
	MediaFormatMusic,
	MediaFormatManga,
	MediaFormatNovel,
	MediaFormatOneShot,
}

var allMediaListSort = []MediaListSort{
	MediaListSortMediaID,
	MediaListSortMediaIDDesc,
	MediaListSortScore,
	MediaListSortScoreDesc,
	MediaListSortStatus,
	MediaListSortStatusDesc,
	MediaListSortProgress,
	MediaListSortProgressDesc,
	MediaListSortProgressVolumes,
	MediaListSortProgressVolumesDesc,
	MediaListSortRepeat,
	MediaListSortRepeatDesc,
	MediaListSortPriority,
	MediaListSortPriorityDesc,
	MediaListSortStartedOn,
	MediaListSortStartedOnDesc,
	MediaListSortFinishedOn,
	MediaListSortFinishedOnDesc,
	MediaListSortAddedTime,
	MediaListSortAddedTimeDesc,
	MediaListSortUpdatedTime,
	MediaListSortUpdatedTimeDesc,
	MediaListSortMediaTitleRomaji,
	MediaListSortMediaTitleRomajiDesc,
	MediaListSortMediaTitleEnglish,
	MediaListSortMediaTitleEnglishDesc,
	MediaListSortMediaTitleNative,
	MediaListSortMediaTitleNativeDesc,
	MediaListSortMediaPopularity,
	MediaListSortMediaPopularityDesc,
}

var allMediaListStatus = []MediaListStatus{
	MediaListStatusCurrent,
	MediaListStatusPlanning,
	MediaListStatusCompleted,
	MediaListStatusDropped,
	MediaListStatusPaused,
	MediaListStatusRepeating,
}

var allMediaRankType = []MediaRankType{
	MediaRankTypeRated,
	MediaRankTypePopular,
}

var allMediaRelation = []MediaRelation{
	MediaRelationAdaptation,
	MediaRelationPrequel,
	MediaRelationSequel,
	MediaRelationParent,
	MediaRelationSideStory,
	MediaRelationCharacter,
	MediaRelationSummary,
	MediaRelationAlternative,
	MediaRelationSpinOff,
	MediaRelationOther,
	MediaRelationSource,
	MediaRelationCompilation,
	MediaRelationContains,
}

var allMediaSeason = []MediaSeason{
	MediaSeasonWinter,
	MediaSeasonSpring,
	MediaSeasonSummer,
	MediaSeasonFall,
}

var allMediaSort = []MediaSort{
	MediaSortID,
	MediaSortIDDesc,
	MediaSortTitleRomaji,
	MediaSortTitleRomajiDesc,
	MediaSortTitleEnglish,
	MediaSortTitleEnglishDesc,
	MediaSortTitleNative,
	MediaSortTitleNativeDesc,
	MediaSortType,
	MediaSortTypeDesc,
	MediaSortFormat,
	MediaSortFormatDesc,
	MediaSortStartDate,
	MediaSortStartDateDesc,
	MediaSortEndDate,
	MediaSortEndDateDesc,
	MediaSortScore,
	MediaSortScoreDesc,
	MediaSortPopularity,
	MediaSortPopularityDesc,
	MediaSortTrending,
	MediaSortTrendingDesc,
	MediaSortEpisodes,
	MediaSortEpisodesDesc,
	MediaSortDuration,
	MediaSortDurationDesc,
	MediaSortStatus,
	MediaSortStatusDesc,
	MediaSortChapters,
	MediaSortChaptersDesc,
	MediaSortVolumes,
	MediaSortVolumesDesc,
	MediaSortUpdatedAt,
	MediaSortUpdatedAtDesc,
	MediaSortSearchMatch,
	MediaSortFavourites,
	MediaSortFavouritesDesc,
}

var allMediaSource = []MediaSource{
	MediaSourceOriginal,
	MediaSourceManga,
	MediaSourceLightNovel,
	MediaSourceVisualNovel,
	MediaSourceVideoGame,
	MediaSourceOther,
	MediaSourceNovel,
	MediaSourceDoujinshi,
	MediaSourceAnime,
	MediaSourceWebNovel,
	MediaSourceLiveAction,
	MediaSourceGame,
	MediaSourceComic,
	MediaSourceMultimediaProject,
	MediaSourcePictureBook,
}

var allMediaStatus = []MediaStatus{
	MediaStatusFinished,
	MediaStatusReleasing,
	MediaStatusNotYetReleased,
	MediaStatusCancelled,
	MediaStatusHiatus,
}

var allMediaTrendSort = []MediaTrendSort{
	MediaTrendSortID,
	MediaTrendSortIDDesc,
	MediaTrendSortMediaID,
	MediaTrendSortMediaIDDesc,
	MediaTrendSortDate,
	MediaTrendSortDateDesc,
	MediaTrendSortScore,
	MediaTrendSortScoreDesc,
	MediaTrendSortPopularity,
	MediaTrendSortPopularityDesc,
	MediaTrendSortTrending,
	MediaTrendSortTrendingDesc,
	MediaTrendSortEpisode,
	MediaTrendSortEpisodeDesc,
}

var allMediaType = []MediaType{
	MediaTypeAnime,
	MediaTypeManga,
}

var allModActionType = []ModActionType{
	ModActionTypeNote,
	ModActionTypeBan,
	ModActionTypeDelete,
	ModActionTypeEdit,
	ModActionTypeExpire,
	ModActionTypeReport,
	ModActionTypeReset,
	ModActionTypeAnon,
}

var allModRole = []ModRole{
	ModRoleAdmin,
	ModRoleLeadDeveloper,
	ModRoleDeveloper,
	ModRoleLeadCommunity,
	ModRoleCommunity,
	ModRoleDiscordCommunity,
	ModRoleLeadAnimeData,
	ModRoleAnimeData,
	ModRoleLeadMangaData,
	ModRoleMangaData,
	ModRoleLeadSocialMedia,
	ModRoleSocialMedia,
	ModRoleRetired,
	ModRoleCharacterData,
	ModRoleStaffData,
}

var allNotificationType = []NotificationType{
	NotificationTypeActivityMessage,
	NotificationTypeActivityReply,
	NotificationTypeFollowing,
	NotificationTypeActivityMention,
	NotificationTypeThreadCommentMention,
	NotificationTypeThreadSubscribed,
	NotificationTypeThreadCommentReply,
	NotificationTypeAiring,
	NotificationTypeActivityLike,
	NotificationTypeActivityReplyLike,
	NotificationTypeThreadLike,
	NotificationTypeThreadCommentLike,
	NotificationTypeActivityReplySubscribed,
	NotificationTypeRelatedMediaAddition,
	NotificationTypeMediaDataChange,
	NotificationTypeMediaMerge,
	NotificationTypeMediaDeletion,
	NotificationTypeMediaSubmissionUpdate,
	NotificationTypeStaffSubmissionUpdate,
	NotificationTypeCharacterSubmissionUpdate,
}

var allRecommendationRating = []RecommendationRating{
	RecommendationRatingNoRating,
	RecommendationRatingRateUp,
	RecommendationRatingRateDown,
}

var allRecommendationSort = []RecommendationSort{
	RecommendationSortID,
	RecommendationSortIDDesc,
	RecommendationSortRating,
	RecommendationSortRatingDesc,
}

var allReviewRating = []ReviewRating{
	ReviewRatingNoVote,
	ReviewRatingUpVote,
	ReviewRatingDownVote,
}

var allReviewSort = []ReviewSort{
	ReviewSortID,
	ReviewSortIDDesc,
	ReviewSortScore,
	ReviewSortScoreDesc,
	ReviewSortRating,
	ReviewSortRatingDesc,
	ReviewSortCreatedAt,
	ReviewSortCreatedAtDesc,
	ReviewSortUpdatedAt,
	ReviewSortUpdatedAtDesc,
}

var allRevisionHistoryAction = []RevisionHistoryAction{
	RevisionHistoryActionCreate,
	RevisionHistoryActionEdit,
}

var allScoreFormat = []ScoreFormat{
	ScoreFormatPoint100,
	ScoreFormatPoint10Decimal,
	ScoreFormatPoint10,
	ScoreFormatPoint5,
	ScoreFormatPoint3,
}

var allSiteTrendSort = []SiteTrendSort{
	SiteTrendSortDate,
	SiteTrendSortDateDesc,
	SiteTrendSortCount,
	SiteTrendSortCountDesc,
	SiteTrendSortChange,
	SiteTrendSortChangeDesc,
}

var allStaffLanguage = []StaffLanguage{
	StaffLanguageJapanese,
	StaffLanguageEnglish,
	StaffLanguageKorean,
	StaffLanguageItalian,
	StaffLanguageSpanish,
	StaffLanguagePortuguese,
	StaffLanguageFrench,
	StaffLanguageGerman,
	StaffLanguageHebrew,
	StaffLanguageHungarian,
}

var allStaffSort = []StaffSort{
	StaffSortID,
	StaffSortIDDesc,
	StaffSortRole,
	StaffSortRoleDesc,
	StaffSortLanguage,
	StaffSortLanguageDesc,
	StaffSortSearchMatch,
	StaffSortFavourites,
	StaffSortFavouritesDesc,
	StaffSortRelevance,
}

var allStudioSort = []StudioSort{
	StudioSortID,
	StudioSortIDDesc,
	StudioSortName,
	StudioSortNameDesc,
	StudioSortSearchMatch,
	StudioSortFavourites,
	StudioSortFavouritesDesc,
}

var allSubmissionSort = []SubmissionSort{
	SubmissionSortID,
	SubmissionSortIDDesc,
}

var allSubmissionStatus = []SubmissionStatus{
	SubmissionStatusPending,
	SubmissionStatusRejected,
	SubmissionStatusPartiallyAccepted,
	SubmissionStatusAccepted,
}

var allThreadCommentSort = []ThreadCommentSort{
	ThreadCommentSortID,
	ThreadCommentSortIDDesc,
}

var allThreadSort = []ThreadSort{
	ThreadSortID,
	ThreadSortIDDesc,
	ThreadSortTitle,
	ThreadSortTitleDesc,
	ThreadSortCreatedAt,
	ThreadSortCreatedAtDesc,
	ThreadSortUpdatedAt,
	ThreadSortUpdatedAtDesc,
	ThreadSortRepliedAt,
	ThreadSortRepliedAtDesc,
	ThreadSortReplyCount,
	ThreadSortReplyCountDesc,
	ThreadSortViewCount,
	ThreadSortViewCountDesc,
	ThreadSortIsSticky,
	ThreadSortSearchMatch,
}

var allUserSort = []UserSort{
	UserSortID,
	UserSortIDDesc,
	UserSortUsername,
	UserSortUsernameDesc,
	UserSortWatchedTime,
	UserSortWatchedTimeDesc,
	UserSortChaptersRead,
	UserSortChaptersReadDesc,
	UserSortSearchMatch,
}

var allUserStaffNameLanguage = []UserStaffNameLanguage{
	UserStaffNameLanguageRomajiWestern,
	UserStaffNameLanguageRomaji,
	UserStaffNameLanguageNative,
}

var allUserStatisticsSort = []UserStatisticsSort{
	UserStatisticsSortID,
	UserStatisticsSortIDDesc,
	UserStatisticsSortCount,
	UserStatisticsSortCountDesc,
	UserStatisticsSortProgress,
	UserStatisticsSortProgressDesc,
	UserStatisticsSortMeanScore,
	UserStatisticsSortMeanScoreDesc,
}

var allUserTitleLanguage = []UserTitleLanguage{
	UserTitleLanguageRomaji,
	UserTitleLanguageEnglish,
	UserTitleLanguageNative,
	UserTitleLanguageRomajiStylised,
	UserTitleLanguageEnglishStylised,
	UserTitleLanguageNativeStylised,
}
