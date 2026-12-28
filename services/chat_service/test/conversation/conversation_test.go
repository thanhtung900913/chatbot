package conversation_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"chat-service/internal/middleware"
	"chat-service/internal/modules/conversation"
	"chat-service/internal/platform/response"
	"chat-service/pkg/jwt"
)

type fakeBlacklist struct {
	blocked map[string]bool
	err     error
}

func (f *fakeBlacklist) IsBlacklisted(_ context.Context, jti string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.blocked[jti], nil
}

type fakeConversationRepo struct {
	seq     int
	items   map[string]*conversation.Conversation
	deleted map[string]bool
	err     error
}

func newFakeRepo() *fakeConversationRepo {
	return &fakeConversationRepo{
		items:   make(map[string]*conversation.Conversation),
		deleted: make(map[string]bool),
	}
}

func (f *fakeConversationRepo) Create(_ context.Context, userID string, title string) (*conversation.Conversation, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.seq++
	now := time.Now().UTC().Add(time.Duration(f.seq) * time.Second)
	c := &conversation.Conversation{
		ID:        fmt.Sprintf("conv-%d", f.seq),
		UserID:    userID,
		Title:     title,
		CreatedAt: now,
		UpdatedAt: now,
	}
	f.items[c.ID] = c
	cp := *c
	return &cp, nil
}

func (f *fakeConversationRepo) List(_ context.Context, userID string, params conversation.ListConversationsParams) ([]conversation.Conversation, int64, error) {
	if f.err != nil {
		return nil, 0, f.err
	}
	var filtered []conversation.Conversation
	for _, c := range f.items {
		if f.deleted[c.ID] || c.UserID != userID || c.IsArchived != params.Archived {
			continue
		}
		filtered = append(filtered, *c)
	}
	sort.Slice(filtered, func(i, j int) bool {
		if !params.Archived && filtered[i].IsPinned != filtered[j].IsPinned {
			return filtered[i].IsPinned
		}
		return filtered[i].UpdatedAt.After(filtered[j].UpdatedAt)
	})
	total := int64(len(filtered))
	start := (params.Page - 1) * params.PageSize
	if start >= len(filtered) {
		return []conversation.Conversation{}, total, nil
	}
	end := start + params.PageSize
	if end > len(filtered) {
		end = len(filtered)
	}
	return filtered[start:end], total, nil
}

func (f *fakeConversationRepo) GetByID(_ context.Context, userID string, id string) (*conversation.Conversation, error) {
	if f.err != nil {
		return nil, f.err
	}
	c, ok := f.items[id]
	if !ok || f.deleted[id] || c.UserID != userID {
		return nil, conversation.ErrNotFound
	}
	cp := *c
	return &cp, nil
}

func (f *fakeConversationRepo) Rename(_ context.Context, userID string, id string, title string) (*conversation.Conversation, error) {
	c, ok := f.items[id]
	if !ok || f.deleted[id] || c.UserID != userID {
		return nil, conversation.ErrNotFound
	}
	c.Title = title
	c.UpdatedAt = c.UpdatedAt.Add(time.Second)
	cp := *c
	return &cp, nil
}

func (f *fakeConversationRepo) Archive(_ context.Context, userID string, id string) (*conversation.Conversation, error) {
	c, ok := f.items[id]
	if !ok || f.deleted[id] || c.UserID != userID {
		return nil, conversation.ErrNotFound
	}
	now := time.Now().UTC()
	c.IsArchived = true
	if c.ArchivedAt == nil {
		c.ArchivedAt = &now
	}
	c.IsPinned = false
	c.PinnedAt = nil
	c.UpdatedAt = now
	cp := *c
	return &cp, nil
}

func (f *fakeConversationRepo) Unarchive(_ context.Context, userID string, id string) (*conversation.Conversation, error) {
	c, ok := f.items[id]
	if !ok || f.deleted[id] || c.UserID != userID {
		return nil, conversation.ErrNotFound
	}
	c.IsArchived = false
	c.ArchivedAt = nil
	c.UpdatedAt = time.Now().UTC()
	cp := *c
	return &cp, nil
}

func (f *fakeConversationRepo) SetPinned(_ context.Context, userID string, id string, pinned bool) (*conversation.Conversation, error) {
	c, ok := f.items[id]
	if !ok || f.deleted[id] || c.UserID != userID || (pinned && c.IsArchived) {
		return nil, conversation.ErrNotFound
	}
	now := time.Now().UTC()
	c.IsPinned = pinned
	if pinned {
		if c.PinnedAt == nil {
			c.PinnedAt = &now
		}
	} else {
		c.PinnedAt = nil
	}
	c.UpdatedAt = now
	cp := *c
	return &cp, nil
}

func (f *fakeConversationRepo) Delete(_ context.Context, userID string, id string) error {
	c, ok := f.items[id]
	if !ok || f.deleted[id] || c.UserID != userID {
		return conversation.ErrNotFound
	}
	f.deleted[id] = true
	return nil
}

func setupRouter(t *testing.T, repo *fakeConversationRepo, bl *fakeBlacklist) *http.ServeMux {
	t.Helper()

	var mw *middleware.AuthMiddleware
	if bl != nil {
		mw = middleware.NewAuthMiddleware(bl)
	} else {
		mw = middleware.NewAuthMiddleware(nil)
	}

	svc := conversation.NewService(repo)
	handler := conversation.NewHandler(svc)

	mux := http.NewServeMux()
	conversation.RegisterRoutes(mux, handler, mw)

	return mux
}

func makeToken(t *testing.T, userID string, jti string) string {
	t.Helper()

	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadBytes, err := json.Marshal(jwt.Claims{
		Subject: userID,
		ID:      jti,
	})
	if err != nil {
		t.Fatalf("marshal claims failed: %v", err)
	}
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	return header + "." + payload + ".verified-by-kong"
}

func doReq(mux *http.ServeMux, method, path, token, body string) *httptest.ResponseRecorder {
	var r *bytes.Buffer
	if body != "" {
		r = bytes.NewBufferString(body)
	} else {
		r = bytes.NewBuffer(nil)
	}
	req := httptest.NewRequest(method, path, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func decodeConv(t *testing.T, rec *httptest.ResponseRecorder) conversation.ConversationDTO {
	t.Helper()
	var env struct {
		Success bool                              `json:"success"`
		Message string                            `json:"message"`
		Data    conversation.ConversationResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode conversation failed: %v (body: %s)", err, rec.Body.String())
	}
	if !env.Success {
		t.Fatalf("expected success=true, got %+v", env)
	}
	return env.Data.Conversation
}

func TestAllRoutesRequireJWTAndHonorBlacklist(t *testing.T) {
	repo := newFakeRepo()
	bl := &fakeBlacklist{blocked: map[string]bool{"revoked-jti": true}}
	mux := setupRouter(t, repo, bl)

	revokedToken := makeToken(t, "user-1", "revoked-jti")
	routes := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/conversations"},
		{http.MethodGet, "/conversations"},
		{http.MethodGet, "/conversations/conv-1"},
		{http.MethodPatch, "/conversations/conv-1"},
		{http.MethodPost, "/conversations/conv-1/archive"},
		{http.MethodPost, "/conversations/conv-1/unarchive"},
		{http.MethodPut, "/conversations/conv-1/pin"},
		{http.MethodDelete, "/conversations/conv-1"},
	}

	for _, rt := range routes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			if rec := doReq(mux, rt.method, rt.path, "", ""); rec.Code != http.StatusUnauthorized {
				t.Fatalf("missing token got %d, want 401", rec.Code)
			}
			if rec := doReq(mux, rt.method, rt.path, revokedToken, ""); rec.Code != http.StatusUnauthorized {
				t.Fatalf("revoked token got %d, want 401", rec.Code)
			}
		})
	}

	bl.err = errors.New("redis down")
	validToken := makeToken(t, "user-1", "active-jti")
	if rec := doReq(mux, http.MethodGet, "/conversations", validToken, ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("blacklist error got %d, want 503", rec.Code)
	}

	bl.err = nil
	missingSub := makeToken(t, "", "active-jti")
	for _, bad := range []string{"not-a-jwt", "a.!!!.c", missingSub} {
		if rec := doReq(mux, http.MethodGet, "/conversations", bad, ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("bad token %q got %d, want 401", bad, rec.Code)
		}
	}
}

func TestConversationLifecycle(t *testing.T) {
	repo := newFakeRepo()
	mux := setupRouter(t, repo, nil)

	user1Token := makeToken(t, "user-1", "jti-1")
	user2Token := makeToken(t, "user-2", "jti-2")

	// Create with default title.
	rec := doReq(mux, http.MethodPost, "/conversations", user1Token, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create default got %d, want 201 (body: %s)", rec.Code, rec.Body.String())
	}
	c1 := decodeConv(t, rec)
	if c1.Title != conversation.DefaultTitle {
		t.Fatalf("got default title %q, want %q", c1.Title, conversation.DefaultTitle)
	}

	// Create with explicit trimmed title.
	rec = doReq(mux, http.MethodPost, "/conversations", user1Token, `{"title":"  Học Go  "}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create explicit got %d, want 201", rec.Code)
	}
	c2 := decodeConv(t, rec)
	if c2.Title != "Học Go" {
		t.Fatalf("got title %q, want %q", c2.Title, "Học Go")
	}

	// Other user cannot access user-1 conversation.
	if rec := doReq(mux, http.MethodGet, "/conversations/"+c1.ID, user2Token, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-user get got %d, want 404", rec.Code)
	}

	// Detail works for owner.
	rec = doReq(mux, http.MethodGet, "/conversations/"+c1.ID, user1Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get detail got %d, want 200", rec.Code)
	}

	// Rename updates title.
	rec = doReq(mux, http.MethodPatch, "/conversations/"+c1.ID, user1Token, `{"title":"Renamed Chat"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename got %d, want 200", rec.Code)
	}
	if renamed := decodeConv(t, rec); renamed.Title != "Renamed Chat" {
		t.Fatalf("got title %q, want %q", renamed.Title, "Renamed Chat")
	}

	// Pin c1 and verify pinned item appears first in list.
	rec = doReq(mux, http.MethodPut, "/conversations/"+c1.ID+"/pin", user1Token, `{"is_pinned":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("pin got %d, want 200", rec.Code)
	}
	if pinned := decodeConv(t, rec); !pinned.IsPinned || pinned.PinnedAt == nil {
		t.Fatalf("expected pinned conversation, got %+v", pinned)
	}

	rec = doReq(mux, http.MethodGet, "/conversations?page=1&page_size=1", user1Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list got %d, want 200", rec.Code)
	}
	var listEnv struct {
		Success bool                                   `json:"success"`
		Data    conversation.ListConversationsResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listEnv); err != nil {
		t.Fatalf("decode list failed: %v", err)
	}
	if len(listEnv.Data.Items) != 1 || listEnv.Data.Items[0].ID != c1.ID {
		t.Fatalf("expected pinned %s first, got %+v", c1.ID, listEnv.Data.Items)
	}
	if listEnv.Data.Pagination.Total != 2 || listEnv.Data.Pagination.TotalPages != 2 {
		t.Fatalf("unexpected pagination: %+v", listEnv.Data.Pagination)
	}

	// Archive hides c1 from active list, unpins it, and blocks re-pinning.
	rec = doReq(mux, http.MethodPost, "/conversations/"+c1.ID+"/archive", user1Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("archive got %d, want 200", rec.Code)
	}
	archived := decodeConv(t, rec)
	if !archived.IsArchived || archived.IsPinned {
		t.Fatalf("expected archived & unpinned, got %+v", archived)
	}

	if rec := doReq(mux, http.MethodPut, "/conversations/"+c1.ID+"/pin", user1Token, `{"is_pinned":true}`); rec.Code != http.StatusConflict {
		t.Fatalf("pin archived got %d, want 409", rec.Code)
	}

	// Appears in archived list.
	rec = doReq(mux, http.MethodGet, "/conversations?archived=true", user1Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list archived got %d, want 200", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listEnv); err != nil {
		t.Fatalf("decode archived list failed: %v", err)
	}
	if listEnv.Data.Pagination.Total != 1 || listEnv.Data.Items[0].ID != c1.ID {
		t.Fatalf("expected %s in archived list, got %+v", c1.ID, listEnv.Data)
	}

	// Unarchive restores c1.
	rec = doReq(mux, http.MethodPost, "/conversations/"+c1.ID+"/unarchive", user1Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("unarchive got %d, want 200", rec.Code)
	}
	if restored := decodeConv(t, rec); restored.IsArchived || restored.ArchivedAt != nil {
		t.Fatalf("expected unarchived, got %+v", restored)
	}

	// Unpin returns 200.
	rec = doReq(mux, http.MethodPut, "/conversations/"+c1.ID+"/pin", user1Token, `{"is_pinned":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("unpin got %d, want 200", rec.Code)
	}

	// Delete removes conversation (soft-delete).
	rec = doReq(mux, http.MethodDelete, "/conversations/"+c1.ID, user1Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete got %d, want 200", rec.Code)
	}
	var delResp response.Response
	if err := json.Unmarshal(rec.Body.Bytes(), &delResp); err != nil {
		t.Fatalf("decode delete response failed: %v", err)
	}
	if !delResp.Success || delResp.Data != nil {
		t.Fatalf("unexpected delete response: %+v", delResp)
	}
	if rec := doReq(mux, http.MethodGet, "/conversations/"+c1.ID, user1Token, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("get deleted got %d, want 404", rec.Code)
	}
	if rec := doReq(mux, http.MethodDelete, "/conversations/"+c1.ID, user1Token, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("double delete got %d, want 404", rec.Code)
	}
}

func TestConversationValidationErrors(t *testing.T) {
	repo := newFakeRepo()
	mux := setupRouter(t, repo, nil)
	token := makeToken(t, "user-1", "jti-1")
	tooLong := strings.Repeat("a", conversation.MaxTitleLength+1)

	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"create blank title", http.MethodPost, "/conversations", `{"title":"  "}`},
		{"create title too long", http.MethodPost, "/conversations", `{"title":"` + tooLong + `"}`},
		{"create unknown field", http.MethodPost, "/conversations", `{"foo":"bar"}`},
		{"list invalid page", http.MethodGet, "/conversations?page=0", ""},
		{"list invalid page_size", http.MethodGet, "/conversations?page_size=101", ""},
		{"list invalid archived", http.MethodGet, "/conversations?archived=maybe", ""},
		{"rename missing title", http.MethodPatch, "/conversations/conv-1", `{}`},
		{"rename blank title", http.MethodPatch, "/conversations/conv-1", `{"title":"  "}`},
		{"pin missing field", http.MethodPut, "/conversations/conv-1/pin", `{}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := doReq(mux, tc.method, tc.path, token, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("got %d, want 400 (body: %s)", rec.Code, rec.Body.String())
			}
		})
	}
}
