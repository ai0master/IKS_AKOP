package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"akop/internal/chat"
	"akop/internal/llm"
	"akop/internal/project"
	"akop/internal/sources"
)

const (
	chatMaxMsgRunes = 4000 // довжина одного повідомлення користувача
	chatHistory     = 10   // скільки останніх повідомлень іде в запит
	chatBudget      = 5000 // символів уривків документів у запиті
	chatMaxHits     = 5
)

// chatField перевіряє, що поле існує й видиме поточній ролі.
func (s *Server) chatField(w http.ResponseWriter, r *http.Request, code string) (*project.Project, bool) {
	if _, ok := s.node(code); !ok {
		fail(w, project.ErrUnknownField)
		return nil, false
	}
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return nil, false
	}
	if !s.fieldVisible(p, s.who(), code) {
		s.deny(w, r, "це поле вам недоступне")
		return nil, false
	}
	if s.Chats == nil {
		writeErr(w, http.StatusInternalServerError, errors.New("сховище чатів недоступне (перевірте права на папку даних)"))
		return nil, false
	}
	return p, true
}

// getChat — GET /api/chat/{code}: розмова з моделлю по цьому полю.
func (s *Server) getChat(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	p, ok := s.chatField(w, r, code)
	if !ok {
		return
	}
	msgs, err := s.Chats.Get(p.ProjectID, code)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"messages": msgs})
}

// clearChat — DELETE /api/chat/{code}.
func (s *Server) clearChat(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	p, ok := s.chatField(w, r, code)
	if !ok {
		return
	}
	if err := s.Chats.Clear(p.ProjectID, code); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"messages": []chat.Msg{}})
}

// chatContext підбирає уривки документів до питання: докази поля й/або файли ОП.
func (s *Server) chatContext(code, query, from string) (ex []llm.Excerpt, srcs []DraftSource, need []string, err error) {
	var hits []sources.Hit
	if from == "evidence" || from == "all" {
		fe, e := s.readFieldEvidence(code)
		if e != nil {
			return nil, nil, nil, e
		}
		if len(fe.need) > 0 {
			return nil, nil, fe.need, nil
		}
		if len(fe.chunks) > 0 {
			if fe.total <= chatBudget+1000 {
				for _, c := range fe.chunks {
					hits = append(hits, sources.Hit{Chunk: c})
				}
			} else {
				hits = append(hits, sources.Search(fe.chunks, query, chatBudget, chatMaxHits)...)
			}
		}
	}
	if (from == "sources" || from == "all") && s.Src != nil && len(s.Src.List()) > 0 {
		left := chatBudget
		for _, h := range hits {
			left -= len([]rune(h.Text))
		}
		if left > 800 {
			hits = append(hits, sources.Search(s.Src.Chunks(), query, left, chatMaxHits)...)
		}
	}
	for i, h := range hits {
		ex = append(ex, llm.Excerpt{Source: h.DocName, Heading: h.Heading, Page: h.Page, Text: h.Text})
		srcs = append(srcs, DraftSource{N: i + 1, Doc: h.DocName, Heading: h.Heading, Page: h.Page, Snippet: snippet(h.Text, 220)})
	}
	return ex, srcs, nil, nil
}

// aiChat — POST /api/ai/chat {code, message, useText?, from?}: одне повідомлення в розмові по полю.
// Історія зберігається на сервері; контекст (орієнтири НАЗЯВО, текст поля, уривки документів) збирається щоразу заново.
func (s *Server) aiChat(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		UseText *bool  `json:"useText"`
		From    string `json:"from"` // none | sources | evidence | all (типово all)
	}
	if !readJSON(w, r, &b) {
		return
	}
	msg := strings.TrimSpace(b.Message)
	if msg == "" {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("порожнє повідомлення"))
		return
	}
	if utf8.RuneCountInString(msg) > chatMaxMsgRunes {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("повідомлення задовге (до 4000 символів)"))
		return
	}
	from := b.From
	switch from {
	case "":
		from = "all"
	case "none", "sources", "evidence", "all":
	default:
		writeErr(w, http.StatusUnprocessableEntity, errors.New(`невідоме джерело контексту (none, sources, evidence, all)`))
		return
	}
	p, ok := s.chatField(w, r, b.Code)
	if !ok {
		return
	}
	n, _ := s.node(b.Code)
	if n.FieldType == "NUMERIC" || n.FieldType == "URL" {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("для числових полів і посилань чат не потрібен"))
		return
	}
	calls, err := s.calls(TaskChat)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	hist, err := s.Chats.Get(p.ProjectID, b.Code)
	if err != nil {
		fail(w, err)
		return
	}
	if len(hist) > chatHistory {
		hist = hist[len(hist)-chatHistory:]
	}
	useText := b.UseText == nil || *b.UseText
	var ex []llm.Excerpt
	var srcs []DraftSource
	if from != "none" {
		var need []string
		ex, srcs, need, err = s.chatContext(b.Code, msg+" "+n.Title, from)
		if err != nil {
			fail(w, err)
			return
		}
		if len(need) > 0 {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "потрібен текст PDF", "needText": true, "evidence": need})
			return
		}
	}
	system := llm.ChatSystem(n, p.Text(b.Code), useText, ex)
	llmHist := make([]llm.Message, 0, len(hist)+1)
	for _, m := range hist {
		llmHist = append(llmHist, llm.Message{Role: m.Role, Content: m.Content})
	}
	llmHist = append(llmHist, llm.Message{Role: "user", Content: msg})

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Minute)
	defer cancel()
	var reply string
	used, err := tryCalls(ctx, calls, func(a aiCall) (e error) {
		reply, e = a.C.Chat(ctx, a.Model, system, llmHist)
		return e
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	via, _ := json.Marshal(used.via())
	um := chat.Msg{Role: "user", Content: msg}
	am := chat.Msg{Role: "assistant", Content: reply, Via: via}
	if len(srcs) > 0 {
		am.Sources, _ = json.Marshal(srcs)
	}
	if err := s.Chats.Append(p.ProjectID, b.Code, um, am); err != nil {
		fail(w, err)
		return
	}
	all, err := s.Chats.Get(p.ProjectID, b.Code)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"messages": all})
}
