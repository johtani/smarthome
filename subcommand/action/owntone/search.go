package owntone

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/johtani/smarthome/internal/resolver"
	"github.com/johtani/smarthome/subcommand/action"
	"go.opentelemetry.io/otel/codes"
)

const defaultMusicIntentConfidenceThreshold = 0.75

const (
	fallbackPathAliasExpression              = "alias_expression"
	fallbackPathLegacyQuery                  = "legacy_query"
	fallbackPathExternalSearch               = "external_search"
	fallbackPathExternalSearchFallbackAlias  = "external_search_fallback_alias_expression"
	fallbackPathExternalSearchFallbackLegacy = "external_search_fallback_legacy_query"
)

// SearchAndPlayAction represents an action to search for music and play it on Owntone.
type SearchAndPlayAction struct {
	name                           string
	c                              *Client
	musicIntentResolver            MusicIntentResolver
	musicIntentConfidenceThreshold float64
	externalSearcher               ExternalSearcher
}

// SearchAndPlayActionOption customizes SearchAndPlayAction behavior.
type SearchAndPlayActionOption func(*SearchAndPlayAction)

// WithMusicIntentResolver sets the music intent resolver.
func WithMusicIntentResolver(r MusicIntentResolver) SearchAndPlayActionOption {
	return func(a *SearchAndPlayAction) {
		a.musicIntentResolver = r
	}
}

// WithMusicIntentConfidenceThreshold sets the confidence threshold for auto play.
func WithMusicIntentConfidenceThreshold(threshold float64) SearchAndPlayActionOption {
	return func(a *SearchAndPlayAction) {
		if threshold >= 0 {
			a.musicIntentConfidenceThreshold = threshold
		}
	}
}

// WithExternalSearch sets the external music search adapter.
func WithExternalSearch(searcher ExternalSearcher) SearchAndPlayActionOption {
	return func(a *SearchAndPlayAction) {
		a.externalSearcher = searcher
	}
}

func appendMessage(items Items, label string, msg []string, uris []string, loopFunc func(item SearchItem, msg []string) ([]string, []string)) ([]string, []string) {
	if items.Total > 0 {
		msg = append(msg, fmt.Sprintf("# %s (%d)", label, items.Total))
		for _, item := range items.Items {
			msg, uris = loopFunc(item, msg)
		}
	}
	return msg, uris
}

// Run executes the SearchAndPlayAction.
func (a SearchAndPlayAction) Run(ctx context.Context, query string) (message string, runErr error) {
	ctx, span := action.StartRunSpan(ctx, "owntone", "SearchAndPlayAction.Run", query)
	defer func() {
		if runErr != nil {
			span.RecordError(runErr)
			span.SetStatus(codes.Error, runErr.Error())
		}
		span.End()
	}()

	searchQuery := Parse(query)
	originalKeyword := strings.Join(searchQuery.Terms, " ")
	searchKeyword := normalizeSearchKeyword(originalKeyword, a.c.config.SearchAliases)
	if strings.TrimSpace(searchKeyword) == "" {
		searchKeyword = originalKeyword
	}
	externalKeyword := originalKeyword
	if a.externalSearcher != nil {
		if k := normalizeSearchKeywordForExternalSearch(originalKeyword, a.c.config.SearchAliases); strings.TrimSpace(k) != "" {
			externalKeyword = k
		}
	}
	keywords := buildSearchKeywords(originalKeyword, searchKeyword)
	types := searchQuery.TypeArray()

	if intent, path, ok := a.resolveMusicIntent(ctx, originalKeyword); ok {
		if names := intent.genreOnlyNames(a.c.config.SearchAliases); len(names) > 0 && slices.Contains(types, genre) {
			return a.playRequestedGenre(ctx, query, intent, names, searchQuery.Limit)
		}
		strictKeywords := intent.StrictKeywords()
		if len(strictKeywords) > 0 {
			strictExpression := buildSearchExpressionAND(strictKeywords, types)
			if strictExpression != "" {
				strictResult, err := a.c.SearchByExpression(ctx, strictExpression, types, searchQuery.Limit)
				if err == nil && totalSearchResultCount(strictResult) > 0 {
					resolver.RecordDecision(ctx, resolver.DecisionRecord{
						InputTextHash:   hashInputText(originalKeyword),
						ResolverPath:    "music_intent_strict",
						ResolvedCommand: "search and play",
						ResolvedArgs:    query,
						LLMModel:        intent.Model,
					})
					if a.shouldSuggestCandidates(intent, strictResult) {
						resolver.RecordExecution(ctx, resolver.ExecutionRecord{
							ExecutionStatus:  "candidate_only",
							ResolvedCommand:  "search and play",
							ResolvedArgs:     query,
							ResolverPathHint: path,
						})
						return buildCandidateMessage(strictResult, intent), nil
					}
					resolver.RecordExecution(ctx, resolver.ExecutionRecord{
						ExecutionStatus:  "success_music_intent_strict",
						ResolvedCommand:  "search and play",
						ResolvedArgs:     query,
						ResolverPathHint: path,
					})
					return a.playAndBuildMessage(ctx, strictResult, genreKeywordFromIntent(intent, a.c.config.SearchAliases, searchKeyword))
				}
			}
		}
	}

	result, fallbackPath, err := a.searchWithFallback(ctx, keywords, searchKeyword, externalKeyword, types, searchQuery.Limit)
	if err != nil {
		resolver.RecordExecution(ctx, resolver.ExecutionRecord{
			ExecutionStatus:  "search_error",
			ResolvedCommand:  "search and play",
			ResolvedArgs:     query,
			ResolverPathHint: fallbackPath,
		})
		return "Something wrong...", fmt.Errorf("error in SearchAndDisplayAction\n %v", err)
	}

	executionStatus := "success_alias"
	switch fallbackPath {
	case fallbackPathExternalSearch:
		executionStatus = "external_search_success"
	case fallbackPathLegacyQuery:
		executionStatus = "fallback_legacy_success"
	case fallbackPathExternalSearchFallbackAlias:
		executionStatus = "external_search_fallback_alias_success"
	case fallbackPathExternalSearchFallbackLegacy:
		executionStatus = "external_search_fallback_legacy_success"
	}
	resolver.RecordExecution(ctx, resolver.ExecutionRecord{
		ExecutionStatus:  executionStatus,
		ResolvedCommand:  "search and play",
		ResolvedArgs:     query,
		ResolverPathHint: fallbackPath,
	})
	return a.playAndBuildMessage(ctx, result, searchKeyword)
}

func (a SearchAndPlayAction) resolveMusicIntent(ctx context.Context, keyword string) (MusicIntent, string, bool) {
	if a.musicIntentResolver == nil {
		return MusicIntent{}, "music_intent_disabled", false
	}
	if strings.TrimSpace(keyword) == "" {
		return MusicIntent{}, a.musicIntentResolver.Path(), false
	}

	intent, err := a.musicIntentResolver.Resolve(ctx, keyword)
	if err != nil {
		slog.WarnContext(ctx, "music intent resolver failed", "path", a.musicIntentResolver.Path(), "error", err)
		resolver.RecordDecision(ctx, resolver.DecisionRecord{
			InputTextHash:   hashInputText(keyword),
			ResolverPath:    "music_intent_error",
			ResolvedCommand: "search and play",
			ResolvedArgs:    keyword,
		})
		return MusicIntent{}, a.musicIntentResolver.Path(), false
	}

	if intent.IsEmpty() {
		resolver.RecordDecision(ctx, resolver.DecisionRecord{
			InputTextHash:   hashInputText(keyword),
			ResolverPath:    "music_intent_empty",
			ResolvedCommand: "search and play",
			ResolvedArgs:    keyword,
			LLMModel:        intent.Model,
		})
		return MusicIntent{}, a.musicIntentResolver.Path(), false
	}

	resolver.RecordDecision(ctx, resolver.DecisionRecord{
		InputTextHash:   hashInputText(keyword),
		ResolverPath:    a.musicIntentResolver.Path(),
		ResolvedCommand: "search and play",
		ResolvedArgs:    keyword,
		LLMModel:        intent.Model,
	})
	return intent, a.musicIntentResolver.Path(), true
}

func (a SearchAndPlayAction) shouldSuggestCandidates(intent MusicIntent, result *SearchResult) bool {
	if intent.Confidence > 0 && intent.Confidence < a.musicIntentConfidenceThreshold {
		return true
	}

	// Tie/ambiguity should be explicit from resolver side to avoid over-triggering.
	return intent.Ambiguous && result != nil && totalSearchResultCount(result) > 0
}

func (a SearchAndPlayAction) playRequestedGenre(ctx context.Context, query string, intent MusicIntent, names []string, limit int) (string, error) {
	clauses := make([]string, 0, len(names))
	for _, name := range names {
		clauses = append(clauses, fmt.Sprintf("genre is \"%s\"", escapeExpressionValue(name)))
	}
	result, err := a.c.SearchByExpression(ctx, strings.Join(clauses, " or "), []SearchType{genre}, limit)
	status := "search_error"
	defer func() {
		resolver.RecordExecution(ctx, resolver.ExecutionRecord{
			ExecutionStatus:  status,
			ResolvedCommand:  "search and play",
			ResolvedArgs:     query,
			ResolverPathHint: "music_intent_genre",
		})
	}()
	if err != nil {
		return "", err
	}
	genres := &SearchResult{Genres: result.Genres}
	status = "candidate_only"
	if len(genres.Genres.Items) == 0 {
		return "No matching genre: " + strings.Join(names, ", "), nil
	}
	item := genres.Genres.Items[0]
	exactMatch := len(names) == 1 && genres.Genres.Total == 1 && strings.EqualFold(item.Name, names[0])
	confident := intent.Confidence > 0 && intent.Confidence >= a.musicIntentConfidenceThreshold
	if !exactMatch || intent.Ambiguous || !confident {
		return buildCandidateMessage(genres, intent), nil
	}
	msg, err := a.playAndBuildMessage(ctx, genres, item.Name)
	if err != nil {
		status = "playback_error"
		return "", err
	}
	status = "success_music_intent_genre"
	return msg, nil
}

func buildCandidateMessage(result *SearchResult, intent MusicIntent) string {
	msg := []string{"Search Results...", "Candidate results only (no autoplay)."}
	if intent.Confidence > 0 {
		msg = append(msg, fmt.Sprintf("Confidence: %.2f", intent.Confidence))
	}
	if strings.TrimSpace(intent.Reason) != "" {
		msg = append(msg, "Resolver note: "+intent.Reason)
	}
	msg, _ = appendMessage(result.Artists, "Artists", msg, nil, func(item SearchItem, msg []string) ([]string, []string) {
		msg = append(msg, fmt.Sprintf(" %v", item.Name))
		return msg, nil
	})
	msg, _ = appendMessage(result.Albums, "Albums", msg, nil, func(item SearchItem, msg []string) ([]string, []string) {
		msg = append(msg, fmt.Sprintf(" %v / %v", item.Name, item.Artist))
		return msg, nil
	})
	msg, _ = appendMessage(result.Tracks, "Tracks", msg, nil, func(item SearchItem, msg []string) ([]string, []string) {
		msg = append(msg, fmt.Sprintf(" %v / %v ", item.Title, item.Artist))
		return msg, nil
	})
	msg, _ = appendMessage(result.Genres, "Genres", msg, nil, func(item SearchItem, msg []string) ([]string, []string) {
		msg = append(msg, fmt.Sprintf(" %v ", item.Name))
		return msg, nil
	})
	return strings.Join(msg, "\n")
}

func (a SearchAndPlayAction) playAndBuildMessage(ctx context.Context, result *SearchResult, genreKeyword string) (string, error) {
	msg := []string{"Search Results..."}
	var uris []string
	msg, uris = appendMessage(result.Artists, "Artists", msg, uris, func(item SearchItem, msg []string) ([]string, []string) {
		msg = append(msg, fmt.Sprintf(" %v", item.Name))
		uris = append(uris, item.URI)
		return msg, uris
	})
	msg, uris = appendMessage(result.Albums, "Albums", msg, uris, func(item SearchItem, msg []string) ([]string, []string) {
		msg = append(msg, fmt.Sprintf(" %v / %v", item.Name, item.Artist))
		uris = append(uris, item.URI)
		return msg, uris
	})
	msg, uris = appendMessage(result.Tracks, "Tracks", msg, uris, func(item SearchItem, msg []string) ([]string, []string) {
		msg = append(msg, fmt.Sprintf(" %v / %v ", item.Title, item.Artist))
		uris = append(uris, item.URI)
		return msg, uris
	})
	msg, uris = appendMessage(result.Genres, "Genres", msg, uris, func(item SearchItem, msg []string) ([]string, []string) {
		msg = append(msg, fmt.Sprintf(" %v ", item.Name))
		return msg, uris
	})

	if len(uris) > 0 || len(result.Genres.Items) > 0 {
		err := a.c.ClearQueue(ctx)
		if err != nil {
			return "", fmt.Errorf("error in ClearQueue\n %v", err)
		}
	}

	if len(uris) > 0 {
		err := a.c.AddItem2QueueAndPlay(ctx, strings.Join(uris, ","), "")
		if err != nil {
			return "", fmt.Errorf("error calling AddItem2QueueAndPlay\n %v", err)
		}
	}

	if len(result.Genres.Items) > 0 {
		err := a.c.AddItem2QueueAndPlay(ctx, "", fmt.Sprintf("genre is \"%s\"", escapeExpressionValue(genreKeyword)))
		if err != nil {
			return "", fmt.Errorf("error calling AddItem2QueueAndPlay with expression\n %v", err)
		}
	}

	if len(msg) > 1 {
		msg = append(msg, "And play these items")
	} else {
		msg = append(msg, "And no play items...")
	}
	return strings.Join(msg, "\n"), nil
}

func (a SearchAndPlayAction) searchWithFallback(ctx context.Context, keywords []string, fallbackKeyword string, externalKeyword string, types []SearchType, limit int) (*SearchResult, string, error) {
	var externalErr error
	if a.externalSearcher != nil {
		result, err := a.externalSearcher.Search(ctx, externalKeyword, types, limit)
		if err == nil && totalSearchResultCount(result) > 0 {
			return result, fallbackPathExternalSearch, nil
		}
		if err != nil {
			externalErr = err
			slog.WarnContext(ctx, "external search failed; falling back to owntone search", "reason", externalSearchFallbackReason(err), "error", err)
		} else {
			externalErr = ErrExternalSearchNoHits
			slog.WarnContext(ctx, "external search returned no hits; falling back to owntone search", "reason", externalSearchFallbackReason(externalErr))
		}
	}

	expression := buildSearchExpression(keywords, types)
	if expression == "" {
		result, err := a.c.Search(ctx, fallbackKeyword, types, limit)
		if externalErr != nil {
			return result, fallbackPathExternalSearchFallbackLegacy, err
		}
		return result, fallbackPathLegacyQuery, err
	}

	result, err := a.c.SearchByExpression(ctx, expression, types, limit)
	if err != nil || totalSearchResultCount(result) == 0 {
		fallback, fallbackErr := a.c.Search(ctx, fallbackKeyword, types, limit)
		if externalErr != nil {
			return fallback, fallbackPathExternalSearchFallbackLegacy, fallbackErr
		}
		return fallback, fallbackPathLegacyQuery, fallbackErr
	}
	if externalErr != nil {
		return result, fallbackPathExternalSearchFallbackAlias, nil
	}
	return result, fallbackPathAliasExpression, nil
}

// NewSearchAndPlayAction creates a new SearchAndPlayAction.
func NewSearchAndPlayAction(client *Client, opts ...SearchAndPlayActionOption) SearchAndPlayAction {
	a := SearchAndPlayAction{
		name:                           "Search and Play music on Owntone by keyword",
		c:                              client,
		musicIntentConfidenceThreshold: defaultMusicIntentConfidenceThreshold,
	}
	for _, opt := range opts {
		opt(&a)
	}
	return a
}

// SearchAndDisplayAction represents an action to search for music and display the results from Owntone.
type SearchAndDisplayAction struct {
	name string
	c    *Client
}

// Run executes the SearchAndDisplayAction.
func (a SearchAndDisplayAction) Run(ctx context.Context, query string) (string, error) {
	ctx, span := action.StartRunSpan(ctx, "owntone", "SearchAndDisplayAction.Run", query)
	defer span.End()
	msg := []string{"Search Results..."}
	// fmt.Println("original query... " + query)
	searchQuery := Parse(query)
	// fmt.Println("Terms... " + strings.Join(searchQuery.Terms, " "))
	result, err := a.c.Search(ctx, strings.Join(searchQuery.Terms, " "), searchQuery.TypeArray(), searchQuery.Limit)
	if err != nil {
		return "Something wrong...", fmt.Errorf("error in SearchAndDisplayAction(terms=%v)\n %v", strings.Join(searchQuery.Terms, " "), err)
	}
	msg, _ = appendMessage(result.Artists, "Artists", msg, nil, func(item SearchItem, msg []string) ([]string, []string) {
		msg = append(msg, fmt.Sprintf(" %v", item.Name))
		return msg, nil
	})
	msg, _ = appendMessage(result.Albums, "Albums", msg, nil, func(item SearchItem, msg []string) ([]string, []string) {
		msg = append(msg, fmt.Sprintf(" %v / %v", item.Name, item.Artist))
		return msg, nil
	})
	msg, _ = appendMessage(result.Tracks, "Tracks", msg, nil, func(item SearchItem, msg []string) ([]string, []string) {
		msg = append(msg, fmt.Sprintf(" %v / %v ", item.Title, item.Artist))
		return msg, nil
	})
	msg, _ = appendMessage(result.Genres, "Genres", msg, nil, func(item SearchItem, msg []string) ([]string, []string) {
		msg = append(msg, fmt.Sprintf(" %v ", item.Name))
		return msg, nil
	})

	return strings.Join(msg, "\n"), nil
}

// NewSearchAndDisplayAction creates a new SearchAndDisplayAction.
func NewSearchAndDisplayAction(client *Client) SearchAndDisplayAction {
	return SearchAndDisplayAction{
		name: "Search music by keyword on Owntone and display results",
		c:    client,
	}

}

func totalSearchResultCount(result *SearchResult) int {
	if result == nil {
		return 0
	}
	return result.Artists.Total + result.Albums.Total + result.Tracks.Total + result.Genres.Total + result.Playlists.Total
}

func hashInputText(text string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(text)))
	return hex.EncodeToString(sum[:12])
}

func genreKeywordFromIntent(intent MusicIntent, aliases map[string]string, fallback string) string {
	for _, candidate := range intent.GenreCandidates {
		normalized := normalizeSearchKeyword(candidate, aliases)
		if strings.TrimSpace(normalized) != "" {
			return normalized
		}
	}
	return fallback
}
