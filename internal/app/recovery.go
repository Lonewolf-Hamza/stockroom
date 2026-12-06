package app

import (
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Security questions let people set a new password themselves when they've forgotten it,
// without the Admin and without email. Answers are stored hashed, like passwords.

const securityQuestionCount = 3

// normalizeAnswer makes answers forgiving about case and spacing: "  New  York " matches "new york".
func normalizeAnswer(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// limited counts failures under key and reports whether max were reached within window.
func (s *Server) limited(key string, add bool, max int, window time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cut := time.Now().Add(-window)
	var keep []time.Time
	for _, t := range s.loginFails[key] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if add {
		keep = append(keep, time.Now())
	}
	s.loginFails[key] = keep
	return len(keep) >= max
}

// Per account: 5 wrong tries an hour, whichever computer they come from.
func (s *Server) recoverLocked(username string, add bool) bool {
	return s.limited("recover:"+username, add, 5, time.Hour)
}

func loadQuestions(q queryer, uid int64) ([]string, error) {
	rows, err := q.Query(`SELECT question FROM security_questions WHERE user_id=? ORDER BY position`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// GET /api/me/security: the questions this person has chosen (never the answers).
func (s *Server) handleGetSecurity(w http.ResponseWriter, r *http.Request, u *User) error {
	qs, err := loadQuestions(s.DB, u.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"questions": qs})
	return nil
}

// PUT /api/me/security: choose or replace your questions. Needs your current password.
func (s *Server) handleSaveSecurity(w http.ResponseWriter, r *http.Request, u *User) error {
	var in struct {
		Password  string `json:"password"`
		Questions []struct {
			Question string `json:"question"`
			Answer   string `json:"answer"`
		} `json:"questions"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	var hash string
	s.DB.QueryRow(`SELECT password_hash FROM users WHERE id=?`, u.ID).Scan(&hash)
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		return bad("Your current password is wrong.")
	}
	if len(in.Questions) != securityQuestionCount {
		return bad("Please choose 3 questions and answer each one.")
	}
	seen := map[string]bool{}
	type qa struct{ q, hash string }
	var rows []qa
	for _, x := range in.Questions {
		q := strings.Join(strings.Fields(x.Question), " ")
		a := normalizeAnswer(x.Answer)
		if len([]rune(q)) < 5 || len([]rune(q)) > 200 {
			return bad("Each question needs 5 to 200 characters.")
		}
		if seen[strings.ToLower(q)] {
			return bad("Please choose 3 different questions.")
		}
		seen[strings.ToLower(q)] = true
		if len([]rune(a)) < 2 {
			return bad("Each answer needs at least 2 characters.")
		}
		if len([]rune(a)) > 200 {
			return bad("Answers can be at most 200 characters.")
		}
		h, err := hashPassword(a)
		if err != nil {
			return err
		}
		rows = append(rows, qa{q, h})
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM security_questions WHERE user_id=?`, u.ID); err != nil {
		return err
	}
	for i, x := range rows {
		if _, err := tx.Exec(`INSERT INTO security_questions(user_id,position,question,answer_hash) VALUES(?,?,?,?)`, u.ID, i, x.q, x.hash); err != nil {
			return err
		}
	}
	audit(tx, 0, u.ID, "security.questions", "user", u.ID, "Set their security questions")
	if err := tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// recoverUser finds an active account that has security questions.
func (s *Server) recoverUser(username string) (int64, []string, error) {
	var uid int64
	var active bool
	err := s.DB.QueryRow(`SELECT id,active FROM users WHERE username=?`, strings.ToLower(strings.TrimSpace(username))).Scan(&uid, &active)
	noWay := bad("This account can't be reset with security questions. Ask the Admin or your project manager to set a new password.")
	if err != nil || !active {
		return 0, nil, noWay
	}
	qs, err := loadQuestions(s.DB, uid)
	if err != nil {
		return 0, nil, err
	}
	if len(qs) != securityQuestionCount {
		return 0, nil, noWay
	}
	return uid, qs, nil
}

// POST /api/recover/questions {username}: the questions to answer.
func (s *Server) handleRecoverQuestions(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Username string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if s.tooManyFails(s.clientIP(r), false) {
		return &apiError{http.StatusTooManyRequests, "Too many wrong attempts. Please wait 15 minutes and try again."}
	}
	_, qs, err := s.recoverUser(in.Username)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"questions": qs})
	return nil
}

// POST /api/recover {username, answers, password}: all answers right sets the new password and signs in.
func (s *Server) handleRecover(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username string   `json:"username"`
		Answers  []string `json:"answers"`
		Password string   `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	ip := s.clientIP(r)
	username := strings.ToLower(strings.TrimSpace(in.Username))
	tooMany := &apiError{http.StatusTooManyRequests, "Too many wrong answers. Please wait an hour and try again, or ask the Admin to set a new password."}
	if s.tooManyFails(ip, false) || s.recoverLocked(username, false) {
		return tooMany
	}
	uid, _, err := s.recoverUser(username)
	if err != nil {
		return err
	}
	if err := checkPassword(in.Password); err != nil {
		return err
	}
	if len(in.Answers) != securityQuestionCount {
		return bad("Please answer all 3 questions.")
	}
	rows, err := s.DB.Query(`SELECT answer_hash FROM security_questions WHERE user_id=? ORDER BY position`, uid)
	if err != nil {
		return err
	}
	var hashes []string
	for rows.Next() {
		var h string
		rows.Scan(&h)
		hashes = append(hashes, h)
	}
	rows.Close()
	ok := len(hashes) == securityQuestionCount
	for i := range hashes {
		// Check every answer, so the time taken doesn't say which one was wrong.
		if bcrypt.CompareHashAndPassword([]byte(hashes[i]), []byte(normalizeAnswer(in.Answers[i]))) != nil {
			ok = false
		}
	}
	if !ok {
		s.tooManyFails(ip, true)
		if s.recoverLocked(username, true) {
			audit(s.DB, 0, uid, "password.recover_locked", "user", uid, "Too many wrong security answers from "+ip)
			return tooMany
		}
		audit(s.DB, 0, uid, "password.recover_failed", "user", uid, "Wrong security answers from "+ip)
		return bad("One or more answers are wrong.")
	}
	nh, err := hashPassword(in.Password)
	if err != nil {
		return err
	}
	if _, err := s.DB.Exec(`UPDATE users SET password_hash=?, must_change_pw=0 WHERE id=?`, nh, uid); err != nil {
		return err
	}
	s.DB.Exec(`DELETE FROM sessions WHERE user_id=?`, uid)
	audit(s.DB, 0, uid, "password.recover", "user", uid, "Set a new password with security questions from "+ip)
	if err := s.startSession(w, r, uid); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}
