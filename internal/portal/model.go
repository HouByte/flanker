// Package portal owns published agent pages, anonymous visitor sessions, and
// the capability bridge that turns visitor questions into agent runs.
package portal

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	// RuntimeAgentKey is the generic agent definition key used by portal runs.
	RuntimeAgentKey = "portal"
	// ChannelPortal marks browser-originated anonymous sessions.
	ChannelPortal = "portal"
	// PublicationStatusPublished marks an active publication.
	PublicationStatusPublished = "published"
	// PublicationStatusDeleted marks a soft-deleted publication.
	PublicationStatusDeleted = "deleted"
	// VisibilityOpen allows any visitor with the link to use a publication.
	VisibilityOpen = "open"
	// VisibilityLocal limits a publication to loopback visitors.
	VisibilityLocal = "local"
	// SessionStatusActive marks a usable visitor session.
	SessionStatusActive = "active"
	// DefaultPortalName is the neutral display name used before an administrator customizes it.
	DefaultPortalName = "Agent 门户"

	// MaxPromptLines is the hard line budget for a publication rule prompt.
	MaxPromptLines = 21
	// DefaultListLimit is the default portal list page size.
	DefaultListLimit = 50
	// MaxListLimit is the largest portal list page size.
	MaxListLimit = 200
	// MaxQuickLinks is the maximum number of publication quick links.
	MaxQuickLinks = 20
	// MaxKnowledgeDirs is the maximum number of stored knowledge roots.
	MaxKnowledgeDirs = 50
	// MaxMessageRunes is the maximum length of one visitor question.
	MaxMessageRunes = 4000
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// QuickLink is one external link shown beside a published agent.
type QuickLink struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Publication is the stored, editable description of one Portal agent page.
type Publication struct {
	ID              platform.ID
	Slug            string
	PortalName      string
	PortalDesc      string
	PromptText      string
	PromptSHA256    string
	KnowledgeDirs   []string
	Visibility      string
	ModelBindingID  platform.ID
	ReasoningEffort model.ReasoningEffort
	QuickLinks      []QuickLink
	Status          string
	Revision        platform.Revision
	CreatedAt       time.Time
	UpdatedAt       time.Time
	DeletedAt       *time.Time
}

// Session is one browser-originated visitor conversation context.
type Session struct {
	ID               platform.ID
	Channel          string
	Title            string
	PublicationID    *platform.ID
	AgentSlug        string
	AgentName        string
	AgentDescription string
	VisitorKey       *string
	VisitorIP        *string
	Status           string
	Revision         platform.Revision
	CreatedAt        time.Time
	UpdatedAt        time.Time
	DeletedAt        *time.Time
}

// PublicationDTO is the management representation of one publication.
type PublicationDTO struct {
	ID              string            `json:"id"`
	Slug            string            `json:"slug"`
	PortalName      string            `json:"portal_name"`
	PortalDesc      string            `json:"portal_desc"`
	Prompt          string            `json:"prompt"`
	PromptSHA256    string            `json:"prompt_sha256"`
	KnowledgeDirs   []string          `json:"knowledge_dirs"`
	Visibility      string            `json:"visibility"`
	ModelBindingID  string            `json:"model_binding_id"`
	ReasoningEffort string            `json:"reasoning_effort"`
	QuickLinks      []QuickLink       `json:"quick_links"`
	Status          string            `json:"status"`
	Revision        platform.Revision `json:"revision"`
	CreatedAtMs     int64             `json:"created_at_ms"`
	UpdatedAtMs     int64             `json:"updated_at_ms"`
}

// PublicationPageDTO is a cursor-paginated publication list.
type PublicationPageDTO struct {
	Items      []PublicationDTO `json:"items"`
	NextCursor *string          `json:"next_cursor"`
	HasMore    bool             `json:"has_more"`
}

// PublicAgentDTO is the anonymous representation of one published agent.
type PublicAgentDTO struct {
	Slug        string      `json:"slug"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	QuickLinks  []QuickLink `json:"quick_links"`
}

// PublicAgentListDTO is the public portal directory.
type PublicAgentListDTO struct {
	Items []PublicAgentDTO `json:"items"`
}

// SessionDTO is the visitor-safe summary of one session.
type SessionDTO struct {
	ID          string            `json:"id"`
	AgentSlug   string            `json:"agent_slug"`
	AgentName   string            `json:"agent_name"`
	Title       string            `json:"title"`
	Status      string            `json:"status"`
	Revision    platform.Revision `json:"revision"`
	CreatedAtMs int64             `json:"created_at_ms"`
	UpdatedAtMs int64             `json:"updated_at_ms"`
}

// SessionPageDTO is a cursor-paginated visitor session list.
type SessionPageDTO struct {
	Items      []SessionDTO `json:"items"`
	NextCursor *string      `json:"next_cursor"`
	HasMore    bool         `json:"has_more"`
}

// PortalMessageDTO is one user or assistant message derived from an agent run.
type PortalMessageDTO struct {
	ID          string  `json:"id"`
	RunID       string  `json:"run_id"`
	Role        string  `json:"role"`
	Content     string  `json:"content"`
	Status      string  `json:"status"`
	ErrorCode   *string `json:"error_code"`
	CreatedAtMs int64   `json:"created_at_ms"`
	UpdatedAtMs int64   `json:"updated_at_ms"`
}

// SessionDetailDTO returns one owned session together with its conversation.
type SessionDetailDTO struct {
	SessionDTO
	Messages []PortalMessageDTO `json:"messages"`
}

// MessageResultDTO reports the queued run and the refreshed session.
type MessageResultDTO struct {
	RunID   string           `json:"run_id"`
	Session SessionDetailDTO `json:"session"`
}

// QuestionSummaryDTO is the management summary of one Portal conversation.
type QuestionSummaryDTO struct {
	ID            string  `json:"id"`
	PublicationID *string `json:"publication_id"`
	AgentSlug     string  `json:"agent_slug"`
	AgentName     string  `json:"agent_name"`
	VisitorIP     *string `json:"visitor_ip"`
	Question      string  `json:"question"`
	LatestRunID   string  `json:"latest_run_id"`
	Status        string  `json:"status"`
	QuestionCount int     `json:"question_count"`
	AskedAtMs     int64   `json:"asked_at_ms"`
	CreatedAtMs   int64   `json:"created_at_ms"`
	UpdatedAtMs   int64   `json:"updated_at_ms"`
}

// QuestionPageDTO is a cursor-paginated management list of Portal conversations.
type QuestionPageDTO struct {
	Items      []QuestionSummaryDTO `json:"items"`
	NextCursor *string              `json:"next_cursor"`
	HasMore    bool                 `json:"has_more"`
}

// QuestionStepDTO is one safe-to-display step from a Portal run.
type QuestionStepDTO struct {
	RunID       string  `json:"run_id"`
	SequenceNo  int     `json:"sequence_no"`
	Kind        string  `json:"kind"`
	Label       string  `json:"label"`
	Content     string  `json:"content"`
	ErrorCode   *string `json:"error_code"`
	CreatedAtMs int64   `json:"created_at_ms"`
}

// QuestionDetailDTO is the full read-only replay of one Portal conversation.
type QuestionDetailDTO struct {
	QuestionSummaryDTO
	Messages []PortalMessageDTO `json:"messages"`
	Steps    []QuestionStepDTO  `json:"steps"`
}

// PortalSettings is the singleton site-level Portal configuration.
type PortalSettings struct {
	PortalName string
	Revision   platform.Revision
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// PortalSettingsDTO is the management representation of the site-level Portal settings.
type PortalSettingsDTO struct {
	PortalName  string            `json:"portal_name"`
	Revision    platform.Revision `json:"revision"`
	CreatedAtMs int64             `json:"created_at_ms"`
	UpdatedAtMs int64             `json:"updated_at_ms"`
}

// PublicPortalSettingsDTO exposes only visitor-visible Portal settings.
type PublicPortalSettingsDTO struct {
	PortalName string `json:"portal_name"`
}

// ToPortalSettingsDTO converts singleton settings into the management representation.
func ToPortalSettingsDTO(item PortalSettings) PortalSettingsDTO {
	return PortalSettingsDTO{
		PortalName:  item.PortalName,
		Revision:    item.Revision,
		CreatedAtMs: platform.UnixMillis(item.CreatedAt),
		UpdatedAtMs: platform.UnixMillis(item.UpdatedAt),
	}
}

// DeletePublicationDTO reports one soft-deleted publication.
type DeletePublicationDTO struct {
	ID       string            `json:"id"`
	Deleted  bool              `json:"deleted"`
	Revision platform.Revision `json:"revision"`
}

// ToPublicationDTO converts a publication into its management representation.
func ToPublicationDTO(item Publication) PublicationDTO {
	knowledgeDirs := append([]string(nil), item.KnowledgeDirs...)
	if knowledgeDirs == nil {
		knowledgeDirs = []string{}
	}
	quickLinks := append([]QuickLink(nil), item.QuickLinks...)
	if quickLinks == nil {
		quickLinks = []QuickLink{}
	}
	return PublicationDTO{
		ID:              item.ID.String(),
		Slug:            item.Slug,
		PortalName:      item.PortalName,
		PortalDesc:      item.PortalDesc,
		Prompt:          item.PromptText,
		PromptSHA256:    item.PromptSHA256,
		KnowledgeDirs:   knowledgeDirs,
		Visibility:      item.Visibility,
		ModelBindingID:  item.ModelBindingID.String(),
		ReasoningEffort: string(item.ReasoningEffort),
		QuickLinks:      quickLinks,
		Status:          item.Status,
		Revision:        item.Revision,
		CreatedAtMs:     platform.UnixMillis(item.CreatedAt),
		UpdatedAtMs:     platform.UnixMillis(item.UpdatedAt),
	}
}

// ToPublicAgentDTO exposes only the visitor-visible publication fields.
func ToPublicAgentDTO(item Publication) PublicAgentDTO {
	quickLinks := append([]QuickLink(nil), item.QuickLinks...)
	if quickLinks == nil {
		quickLinks = []QuickLink{}
	}
	return PublicAgentDTO{
		Slug:        item.Slug,
		Name:        item.PortalName,
		Description: item.PortalDesc,
		QuickLinks:  quickLinks,
	}
}

// ToSessionDTO converts one session into its visitor-safe summary.
func ToSessionDTO(item Session) SessionDTO {
	return SessionDTO{
		ID:          item.ID.String(),
		AgentSlug:   item.AgentSlug,
		AgentName:   item.AgentName,
		Title:       item.Title,
		Status:      item.Status,
		Revision:    item.Revision,
		CreatedAtMs: platform.UnixMillis(item.CreatedAt),
		UpdatedAtMs: platform.UnixMillis(item.UpdatedAt),
	}
}

// ValidateSlug checks the immutable public URL segment.
func ValidateSlug(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return platform.NewValidation("slug", "required", "路径不能为空")
	}
	if len(raw) > 64 {
		return platform.NewValidation("slug", "too_long", "路径不能超过 64 个字符")
	}
	for _, r := range raw {
		if unicode.Is(unicode.Han, r) {
			return platform.NewValidation("slug", "unsupported_language", "路径不支持中文")
		}
	}
	if !slugPattern.MatchString(raw) {
		return platform.NewValidation("slug", "invalid", "路径只能使用小写字母、数字和连字符")
	}
	return nil
}

// NormalizePrompt normalizes the optional user rule prompt and returns its digest.
func NormalizePrompt(raw string) (string, string, error) {
	prompt := strings.ReplaceAll(raw, "\r\n", "\n")
	prompt = strings.ReplaceAll(prompt, "\r", "\n")
	if strings.TrimSpace(prompt) == "" {
		prompt = ""
	} else if lines := strings.Count(prompt, "\n") + 1; lines > MaxPromptLines {
		return "", "", platform.NewValidation("prompt", "too_many_lines", "规则提示词不能超过 21 行")
	}
	sum := sha256.Sum256([]byte(prompt))
	return prompt, hex.EncodeToString(sum[:]), nil
}

// NormalizePublicationName validates and trims a display name.
func NormalizePublicationName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", platform.NewValidation("portal_name", "required", "门户名称不能为空")
	}
	if utf8.RuneCountInString(name) > 120 {
		return "", platform.NewValidation("portal_name", "too_long", "门户名称不能超过 120 个字符")
	}
	return name, nil
}

// NormalizePublicationDescription validates and trims an optional description.
func NormalizePublicationDescription(raw string) (string, error) {
	desc := strings.TrimSpace(raw)
	if utf8.RuneCountInString(desc) > 1000 {
		return "", platform.NewValidation("portal_desc", "too_long", "门户描述不能超过 1000 个字符")
	}
	return desc, nil
}

// NormalizeQuickLinks validates the bounded list of external links.
func NormalizeQuickLinks(raw []QuickLink) ([]QuickLink, error) {
	if len(raw) > MaxQuickLinks {
		return nil, platform.NewValidation("quick_links", "too_many", "快捷链接不能超过 20 个")
	}
	result := make([]QuickLink, 0, len(raw))
	for _, link := range raw {
		name := strings.TrimSpace(link.Name)
		rawURL := strings.TrimSpace(link.URL)
		if name == "" {
			return nil, platform.NewValidation("quick_links", "invalid_name", "快捷链接名称不能为空")
		}
		if utf8.RuneCountInString(name) > 80 {
			return nil, platform.NewValidation("quick_links", "name_too_long", "快捷链接名称不能超过 80 个字符")
		}
		parsed, err := url.Parse(rawURL)
		if err != nil || rawURL == "" || len(rawURL) > 2048 || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, platform.NewValidation("quick_links", "invalid_url", "快捷链接必须使用 http 或 https 地址")
		}
		result = append(result, QuickLink{Name: name, URL: rawURL})
	}
	return result, nil
}

// NormalizeKnowledgeDirs validates stored directory references without reading them.
func NormalizeKnowledgeDirs(raw []string) ([]string, error) {
	if len(raw) > MaxKnowledgeDirs {
		return nil, platform.NewValidation("knowledge_dirs", "too_many", "知识库目录不能超过 50 个")
	}
	result := make([]string, 0, len(raw))
	for _, value := range raw {
		path := strings.TrimSpace(value)
		if path == "" || strings.ContainsRune(path, 0) || len(path) > 1024 {
			return nil, platform.NewValidation("knowledge_dirs", "invalid", "知识库目录不能为空且不能超过 1024 个字符")
		}
		result = append(result, path)
	}
	return result, nil
}

// ValidateVisibility checks the supported publication visibility values.
func ValidateVisibility(raw string) (string, error) {
	switch raw {
	case VisibilityOpen, VisibilityLocal:
		return raw, nil
	default:
		return "", platform.NewValidation("visibility", "invalid", "可见范围必须是 open 或 local")
	}
}

// ValidateReasoningEffort parses the publication reasoning level.
func ValidateReasoningEffort(raw string) (model.ReasoningEffort, error) {
	return model.ParseReasoningEffort(raw)
}

// ValidateMessage normalizes one visitor question.
func ValidateMessage(raw string) (string, error) {
	message := strings.TrimSpace(raw)
	if message == "" {
		return "", platform.NewValidation("message", "required", "问题不能为空")
	}
	if utf8.RuneCountInString(message) > MaxMessageRunes {
		return "", platform.NewValidation("message", "too_long", "问题不能超过 4000 个字符")
	}
	return message, nil
}

func titleFromMessage(message string) string {
	fields := strings.Fields(message)
	title := strings.Join(fields, " ")
	runes := []rune(title)
	if len(runes) > 80 {
		return string(runes[:79]) + "…"
	}
	return title
}

type questionCursor struct {
	Version       int    `json:"v"`
	UpdatedAtMs   int64  `json:"updated_at_ms"`
	ID            string `json:"id"`
	PublicationID string `json:"publication_id"`
}

func encodeQuestionCursor(item Session, publicationID string) (string, error) {
	encoded, err := json.Marshal(questionCursor{
		Version:       1,
		UpdatedAtMs:   platform.UnixMillis(item.UpdatedAt),
		ID:            item.ID.String(),
		PublicationID: publicationID,
	})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

func decodeQuestionCursor(raw, publicationID string) (questionCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return questionCursor{}, platform.NewInvalidCursor("question cursor is not valid base64url")
	}
	var cursor questionCursor
	if err := json.Unmarshal(decoded, &cursor); err != nil || cursor.Version != 1 || cursor.UpdatedAtMs <= 0 {
		return questionCursor{}, platform.NewInvalidCursor("question cursor payload is invalid")
	}
	if cursor.PublicationID != publicationID {
		return questionCursor{}, platform.NewInvalidCursor("question cursor does not match the publication filter")
	}
	if _, err := platform.ParseID(cursor.ID); err != nil {
		return questionCursor{}, platform.NewInvalidCursor("question cursor ID is invalid")
	}
	return cursor, nil
}

type publicationCursor struct {
	Version     int    `json:"v"`
	UpdatedAtMs int64  `json:"updated_at_ms"`
	ID          string `json:"id"`
}

func encodePublicationCursor(item Publication) (string, error) {
	encoded, err := json.Marshal(publicationCursor{
		Version:     1,
		UpdatedAtMs: platform.UnixMillis(item.UpdatedAt),
		ID:          item.ID.String(),
	})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

func decodePublicationCursor(raw string) (publicationCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return publicationCursor{}, platform.NewInvalidCursor("publication cursor is not valid base64url")
	}
	var cursor publicationCursor
	if err := json.Unmarshal(decoded, &cursor); err != nil || cursor.Version != 1 || cursor.UpdatedAtMs <= 0 {
		return publicationCursor{}, platform.NewInvalidCursor("publication cursor payload is invalid")
	}
	if _, err := platform.ParseID(cursor.ID); err != nil {
		return publicationCursor{}, platform.NewInvalidCursor("publication cursor ID is invalid")
	}
	return cursor, nil
}

type sessionCursor struct {
	Version     int    `json:"v"`
	UpdatedAtMs int64  `json:"updated_at_ms"`
	ID          string `json:"id"`
	VisitorHash string `json:"visitor_hash"`
}

func visitorCursorHash(visitorKey string) string {
	sum := sha256.Sum256([]byte(visitorKey))
	return hex.EncodeToString(sum[:])
}

func encodeSessionCursor(item Session, visitorKey string) (string, error) {
	encoded, err := json.Marshal(sessionCursor{
		Version:     1,
		UpdatedAtMs: platform.UnixMillis(item.UpdatedAt),
		ID:          item.ID.String(),
		VisitorHash: visitorCursorHash(visitorKey),
	})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

func decodeSessionCursor(raw, visitorKey string) (sessionCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return sessionCursor{}, platform.NewInvalidCursor("session cursor is not valid base64url")
	}
	var cursor sessionCursor
	if err := json.Unmarshal(decoded, &cursor); err != nil || cursor.Version != 1 || cursor.UpdatedAtMs <= 0 {
		return sessionCursor{}, platform.NewInvalidCursor("session cursor payload is invalid")
	}
	if cursor.VisitorHash != visitorCursorHash(visitorKey) {
		return sessionCursor{}, platform.NewInvalidCursor("session cursor does not match the visitor")
	}
	if _, err := platform.ParseID(cursor.ID); err != nil {
		return sessionCursor{}, platform.NewInvalidCursor("session cursor ID is invalid")
	}
	return cursor, nil
}
