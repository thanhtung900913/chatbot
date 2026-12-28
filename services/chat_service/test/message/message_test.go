package message_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"chat-service/internal/middleware"
	"chat-service/internal/modules/message"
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

type fakeMessageRepo struct {
	convOwners map[string]string
	messages   map[string]*message.Message
	deleted    map[string]bool
}

func newFakeRepo() *fakeMessageRepo {
	return &fakeMessageRepo{
		convOwners: make(map[string]string),
		messages:   make(map[string]*message.Message),
		deleted:    make(map[string]bool),
	}
}

func (f *fakeMessageRepo) isOwner(userID, convID string) bool {
	owner, ok := f.convOwners[convID]
	return ok && owner == userID
}

func (f *fakeMessageRepo) ListByConversation(
	_ context.Context,
	userID string,
	conversationID string,
	params message.ListMessagesParams,
) ([]message.Message, error) {
	if !f.isOwner(userID, conversationID) {
		return nil, message.ErrConversationNotFound
	}

	var list []message.Message
	for _, m := range f.messages {
		if f.deleted[m.ID] || m.ConversationID != conversationID {
			continue
		}
		if params.Cursor != nil {
			if m.CreatedAt.After(params.Cursor.CreatedAt) {
				continue
			}
			if m.CreatedAt.Equal(params.Cursor.CreatedAt) && m.ID >= params.Cursor.ID {
				continue
			}
		}
		list = append(list, *m)
	}

	sort.Slice(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.After(list[j].CreatedAt)
		}
		return list[i].ID > list[j].ID
	})

	if len(list) > params.Limit+1 {
		list = list[:params.Limit+1]
	}
	return list, nil
}

func (f *fakeMessageRepo) GetByID(_ context.Context, userID string, id string) (*message.Message, error) {
	m, ok := f.messages[id]
	if !ok || f.deleted[id] || !f.isOwner(userID, m.ConversationID) {
		return nil, message.ErrNotFound
	}
	cp := *m
	return &cp, nil
}

func (f *fakeMessageRepo) Delete(_ context.Context, userID string, id string) error {
	m, ok := f.messages[id]
	if !ok || f.deleted[id] || !f.isOwner(userID, m.ConversationID) {
		return message.ErrNotFound
	}
	f.deleted[id] = true
	return nil
}

func (f *fakeMessageRepo) SetFeedback(_ context.Context, userID string, id string, feedback string) (*message.Message, error) {
	m, ok := f.messages[id]
	if !ok || f.deleted[id] || !f.isOwner(userID, m.ConversationID) {
		return nil, message.ErrNotFound
	}
	fb := feedback
	now := time.Now().UTC()
	m.Feedback = &fb
	m.FeedbackAt = &now
	m.UpdatedAt = now
	cp := *m
	return &cp, nil
}

func (f *fakeMessageRepo) ClearFeedback(_ context.Context, userID string, id string) (*message.Message, error) {
	m, ok := f.messages[id]
	if !ok || f.deleted[id] || !f.isOwner(userID, m.ConversationID) {
		return nil, message.ErrNotFound
	}
	m.Feedback = nil
	m.FeedbackAt = nil
	m.UpdatedAt = time.Now().UTC()
	cp := *m
	return &cp, nil
}

func setupRouter(repo *fakeMessageRepo, bl *fakeBlacklist) *http.ServeMux {
	var mw *middleware.AuthMiddleware
	if bl != nil {
		mw = middleware.NewAuthMiddleware(bl)
	} else {
		mw = middleware.NewAuthMiddleware(nil)
	}
	svc := message.NewService(repo)
	handler := message.NewHandler(svc)

	mux := http.NewServeMux()
	message.RegisterRoutes(mux, handler, mw)
	return mux
}

func makeToken(t *testing.T, userID, jti string) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadBytes, err := json.Marshal(jwt.Claims{Subject: userID, ID: jti})
	if err != nil {
		t.Fatalf("marshal claims failed: %v", err)
	}
	return header + "." + base64.RawURLEncoding.EncodeToString(payloadBytes) + ".sig"
}

func doReq(mux *http.ServeMux, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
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

func TestAllMessageRoutesRequireAuthAndBlacklist(t *testing.T) {
	repo := newFakeRepo()
	bl := &fakeBlacklist{blocked: map[string]bool{"revoked-jti": true}}
	mux := setupRouter(repo, bl)

	revoked := makeToken(t, "user-1", "revoked-jti")
	routes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/conversations/conv-1/messages"},
		{http.MethodGet, "/messages/msg-1"},
		{http.MethodDelete, "/messages/msg-1"},
		{http.MethodPut, "/messages/msg-1/feedback"},
		{http.MethodDelete, "/messages/msg-1/feedback"},
	}

	for _, rt := range routes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			if rec := doReq(mux, rt.method, rt.path, "", ""); rec.Code != http.StatusUnauthorized {
				t.Fatalf("missing token got %d, want 401", rec.Code)
			}
			if rec := doReq(mux, rt.method, rt.path, revoked, ""); rec.Code != http.StatusUnauthorized {
				t.Fatalf("revoked token got %d, want 401", rec.Code)
			}
		})
	}

	bl.err = errors.New("redis down")
	if rec := doReq(mux, http.MethodGet, "/messages/msg-1", makeToken(t, "user-1", "ok"), ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("blacklist error got %d, want 503", rec.Code)
	}
}

func TestListMessagesCursorPagination(t *testing.T) {
	repo := newFakeRepo()
	repo.convOwners["conv-1"] = "user-1"
	t0 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

	// Two messages share exact timestamp t0 to verify deterministic ID tie-breaking.
	repo.messages["msg-a"] = &message.Message{ID: "msg-a", ConversationID: "conv-1", Role: message.RoleUser, Content: "first", CreatedAt: t0, UpdatedAt: t0}
	repo.messages["msg-b"] = &message.Message{ID: "msg-b", ConversationID: "conv-1", Role: message.RoleAssistant, Content: "second", CreatedAt: t0, UpdatedAt: t0}
	repo.messages["msg-c"] = &message.Message{ID: "msg-c", ConversationID: "conv-1", Role: message.RoleUser, Content: "third", CreatedAt: t0.Add(time.Minute), UpdatedAt: t0.Add(time.Minute)}

	mux := setupRouter(repo, nil)
	owner := makeToken(t, "user-1", "jti-1")
	other := makeToken(t, "user-2", "jti-2")

	// Other user cannot read conversation messages.
	if rec := doReq(mux, http.MethodGet, "/conversations/conv-1/messages", other, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-user list got %d, want 404", rec.Code)
	}

	// Page 1 (limit=2): returns msg-c, msg-b with has_more=true.
	rec := doReq(mux, http.MethodGet, "/conversations/conv-1/messages?limit=2", owner, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("page 1 got %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	var env struct {
		Success bool                         `json:"success"`
		Data    message.ListMessagesResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode page 1 failed: %v", err)
	}
	if !env.Success || !env.Data.HasMore || env.Data.NextCursor == nil {
		t.Fatalf("unexpected page 1 metadata: %+v", env)
	}
	if len(env.Data.Items) != 2 || env.Data.Items[0].ID != "msg-c" || env.Data.Items[1].ID != "msg-b" {
		t.Fatalf("unexpected page 1 items: %+v", env.Data.Items)
	}

	// Page 2 using next_cursor: returns msg-a with has_more=false and no next_cursor.
	rec = doReq(mux, http.MethodGet, "/conversations/conv-1/messages?limit=2&cursor="+*env.Data.NextCursor, owner, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("page 2 got %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	env.Data = message.ListMessagesResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode page 2 failed: %v", err)
	}
	if env.Data.HasMore || env.Data.NextCursor != nil {
		t.Fatalf("expected final page, got %+v", env.Data)
	}
	if len(env.Data.Items) != 1 || env.Data.Items[0].ID != "msg-a" {
		t.Fatalf("unexpected page 2 items: %+v", env.Data.Items)
	}
}

func TestMessageDetailFeedbackAndDelete(t *testing.T) {
	repo := newFakeRepo()
	repo.convOwners["conv-1"] = "user-1"
	now := time.Now().UTC()
	repo.messages["msg-1"] = &message.Message{
		ID:             "msg-1",
		ConversationID: "conv-1",
		Role:           message.RoleAssistant,
		Content:        "hello",
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	mux := setupRouter(repo, nil)
	owner := makeToken(t, "user-1", "jti-1")
	other := makeToken(t, "user-2", "jti-2")

	// Cross-user isolation on every single-message route.
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/messages/msg-1", ""},
		{http.MethodPut, "/messages/msg-1/feedback", `{"feedback":"like"}`},
		{http.MethodDelete, "/messages/msg-1/feedback", ""},
		{http.MethodDelete, "/messages/msg-1", ""},
	} {
		if rec := doReq(mux, tc.method, tc.path, other, tc.body); rec.Code != http.StatusNotFound {
			t.Fatalf("cross-user %s %s got %d, want 404", tc.method, tc.path, rec.Code)
		}
	}

	// Get detail.
	if rec := doReq(mux, http.MethodGet, "/messages/msg-1", owner, ""); rec.Code != http.StatusOK {
		t.Fatalf("get detail got %d, want 200", rec.Code)
	}

	// Set feedback (case-insensitive + trimmed).
	rec := doReq(mux, http.MethodPut, "/messages/msg-1/feedback", owner, `{"feedback":"  LIKE  "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("set feedback got %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	var msgEnv struct {
		Success bool                    `json:"success"`
		Data    message.MessageResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &msgEnv); err != nil {
		t.Fatalf("decode feedback response failed: %v", err)
	}
	if msgEnv.Data.Message.Feedback == nil || *msgEnv.Data.Message.Feedback != "like" || msgEnv.Data.Message.FeedbackAt == nil {
		t.Fatalf("unexpected feedback state: %+v", msgEnv.Data.Message)
	}

	// Clear feedback.
	rec = doReq(mux, http.MethodDelete, "/messages/msg-1/feedback", owner, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("clear feedback got %d, want 200", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &msgEnv); err != nil {
		t.Fatalf("decode clear feedback failed: %v", err)
	}
	if msgEnv.Data.Message.Feedback != nil || msgEnv.Data.Message.FeedbackAt != nil {
		t.Fatalf("expected nil feedback after clear, got %+v", msgEnv.Data.Message)
	}

	// Delete message.
	rec = doReq(mux, http.MethodDelete, "/messages/msg-1", owner, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete got %d, want 200", rec.Code)
	}
	var delResp response.Response
	if err := json.Unmarshal(rec.Body.Bytes(), &delResp); err != nil {
		t.Fatalf("decode delete response failed: %v", err)
	}
	if !delResp.Success || delResp.Data != nil {
		t.Fatalf("unexpected delete envelope: %+v", delResp)
	}
	if rec := doReq(mux, http.MethodGet, "/messages/msg-1", owner, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("get deleted got %d, want 404", rec.Code)
	}
}

func TestMessageValidationErrors(t *testing.T) {
	repo := newFakeRepo()
	mux := setupRouter(repo, nil)
	owner := makeToken(t, "user-1", "jti-1")

	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"limit zero", http.MethodGet, "/conversations/conv-1/messages?limit=0", ""},
		{"limit too high", http.MethodGet, "/conversations/conv-1/messages?limit=101", ""},
		{"limit non-int", http.MethodGet, "/conversations/conv-1/messages?limit=abc", ""},
		{"bad cursor base64", http.MethodGet, "/conversations/conv-1/messages?cursor=!!!", ""},
		{"bad cursor json", http.MethodGet, "/conversations/conv-1/messages?cursor=" + base64.RawURLEncoding.EncodeToString([]byte(`{}`)), ""},
		{"feedback missing", http.MethodPut, "/messages/msg-1/feedback", `{}`},
		{"feedback invalid value", http.MethodPut, "/messages/msg-1/feedback", `{"feedback":"love"}`},
		{"feedback unknown field", http.MethodPut, "/messages/msg-1/feedback", `{"feedback":"like","extra":1}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := doReq(mux, tc.method, tc.path, owner, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("got %d, want 400 (body: %s)", rec.Code, rec.Body.String())
			}
		})
	}
}
