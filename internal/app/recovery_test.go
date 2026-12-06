package app

import (
	"fmt"
	"testing"
	"time"
)

func TestSecurityQuestions(t *testing.T) {
	_, base, admin, _ := setup(t)
	qs := []map[string]string{
		{"question": "What was the name of your first pet?", "answer": "Tommy"},
		{"question": "What was your first job?", "answer": "  Shop   Assistant "},
		{"question": "Favourite teacher?", "answer": "Mr Khan"},
	}

	// Not set yet: nothing to reset with, and the app says so.
	if admin.must("GET", "/api/me", nil, 200)["security_set"] != false {
		t.Fatal("security_set should start false")
	}
	anon := newClient(t, base)
	anon.must("POST", "/api/recover/questions", map[string]string{"username": "olivia"}, 400)
	anon.must("POST", "/api/recover/questions", map[string]string{"username": "nobody"}, 400)

	// Saving needs the current password, 3 different questions and real answers.
	admin.must("PUT", "/api/me/security", map[string]any{"password": "wrong-pass", "questions": qs}, 400)
	admin.must("PUT", "/api/me/security", map[string]any{"password": "password123", "questions": qs[:2]}, 400)
	admin.must("PUT", "/api/me/security", map[string]any{"password": "password123", "questions": []map[string]string{qs[0], qs[0], qs[1]}}, 400)
	admin.must("PUT", "/api/me/security", map[string]any{"password": "password123", "questions": []map[string]string{qs[0], qs[1], {"question": "Favourite teacher?", "answer": " "}}}, 400)
	admin.must("PUT", "/api/me/security", map[string]any{"password": "password123", "questions": qs}, 200)
	if admin.must("GET", "/api/me", nil, 200)["security_set"] != true {
		t.Fatal("security_set should be true")
	}
	got := admin.must("GET", "/api/me/security", nil, 200)["questions"].([]any)
	if len(got) != 3 || got[0] != qs[0]["question"] || got[2] != "Favourite teacher?" {
		t.Fatalf("questions: %v", got)
	}

	// Signed out, the questions come back (in order) for the username, case ignored.
	got = anon.must("POST", "/api/recover/questions", map[string]string{"username": " OLIVIA "}, 200)["questions"].([]any)
	if len(got) != 3 || got[1] != "What was your first job?" {
		t.Fatalf("recover questions: %v", got)
	}

	// Wrong answer, short password: refused, password unchanged.
	anon.must("POST", "/api/recover", map[string]any{"username": "olivia", "answers": []string{"tommy", "shop assistant", "wrong"}, "password": "newpassword1"}, 400)
	anon.must("POST", "/api/recover", map[string]any{"username": "olivia", "answers": []string{"tommy", "shop assistant", "mr khan"}, "password": "short"}, 400)
	anon.must("POST", "/api/recover", map[string]any{"username": "olivia", "answers": []string{"tommy"}, "password": "newpassword1"}, 400)
	newClient(t, base).must("POST", "/api/login", map[string]string{"username": "olivia", "password": "password123"}, 200)

	// Right answers (any case and spacing): new password, signed in, old sessions ended.
	anon.must("POST", "/api/recover", map[string]any{"username": "olivia", "answers": []string{"TOMMY", "shop assistant", " mr  KHAN"}, "password": "newpassword1"}, 200)
	if anon.must("GET", "/api/me", nil, 200)["user"].(map[string]any)["username"] != "olivia" {
		t.Fatal("should be signed in after recovery")
	}
	admin.must("GET", "/api/me", nil, 401)
	newClient(t, base).must("POST", "/api/login", map[string]string{"username": "olivia", "password": "password123"}, 401)
	newClient(t, base).must("POST", "/api/login", map[string]string{"username": "olivia", "password": "newpassword1"}, 200)
}

func TestSecurityQuestionsLockout(t *testing.T) {
	s, base, admin, _ := setup(t)
	admin.must("PUT", "/api/me/security", map[string]any{"password": "password123", "questions": []map[string]string{
		{"question": "Question one?", "answer": "a1"}, {"question": "Question two?", "answer": "a2"}, {"question": "Question three?", "answer": "a3"}}}, 200)
	anon := newClient(t, base)
	wrong := map[string]any{"username": "olivia", "answers": []string{"x", "y", "z"}, "password": "newpassword1"}
	for i := 0; i < 4; i++ {
		anon.must("POST", "/api/recover", wrong, 400)
	}
	anon.must("POST", "/api/recover", wrong, 429)
	// Locked even with the right answers, so guessing can't continue.
	right := map[string]any{"username": "olivia", "answers": []string{"a1", "a2", "a3"}, "password": "newpassword1"}
	anon.must("POST", "/api/recover", right, 429)
	// Another computer is locked out too: the limit is per account.
	s.loginFails = map[string][]time.Time{"recover:olivia": s.loginFails["recover:olivia"]}
	newClient(t, base).must("POST", "/api/recover", right, 429)
	// After the hour passes, it works again.
	s.loginFails = map[string][]time.Time{}
	newClient(t, base).must("POST", "/api/recover", right, 200)
}

func TestSecurityQuestionsSwitchedOffAccount(t *testing.T) {
	_, base, admin, _ := setup(t)
	sam := addMember(t, admin, base, "sam", Member{Role: "member", Perms: Perms{"items.view": Allow}})
	sam.must("PUT", "/api/me/security", map[string]any{"password": "password123", "questions": []map[string]string{
		{"question": "Question one?", "answer": "a1"}, {"question": "Question two?", "answer": "a2"}, {"question": "Question three?", "answer": "a3"}}}, 200)
	id := uid(t, sam)
	admin.must("PUT", fmt.Sprintf("/api/users/%d", id), map[string]any{"active": false}, 200)
	anon := newClient(t, base)
	anon.must("POST", "/api/recover/questions", map[string]string{"username": "sam"}, 400)
	anon.must("POST", "/api/recover", map[string]any{"username": "sam", "answers": []string{"a1", "a2", "a3"}, "password": "newpassword1"}, 400)
}
