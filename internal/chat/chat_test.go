package chat

import (
	"fmt"
	"testing"
)

func TestStore(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if m, err := s.Get("p1", "5.6"); err != nil || len(m) != 0 {
		t.Fatalf("порожньо: %v %v", m, err)
	}
	for i := 0; i < MaxPerField+10; i++ {
		if err := s.Append("p1", "5.6", Msg{Role: "user", Content: fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := s.Get("p1", "5.6")
	if len(m) != MaxPerField || m[len(m)-1].Content != fmt.Sprint(MaxPerField+9) || m[0].Content != "10" || m[0].At == "" {
		t.Fatalf("обрізання: %d %v", len(m), m[0])
	}
	if o, _ := s.Get("p1", "5.7"); len(o) != 0 {
		t.Fatal("розмови полів змішались")
	}
	if o, _ := s.Get("p2", "5.6"); len(o) != 0 {
		t.Fatal("розмови проєктів змішались")
	}
	if err := s.Clear("p1", "5.6"); err != nil {
		t.Fatal(err)
	}
	if m, _ = s.Get("p1", "5.6"); len(m) != 0 {
		t.Fatal("не очищено")
	}
	if _, err := s.Get("../x", "5.6"); err == nil {
		t.Fatal("шлях із ../ має відхилятись")
	}
}
