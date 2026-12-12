package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"connectai-hub/internal/database"
)

type e2e struct {
	t      *testing.T
	s      *Server
	srv    *httptest.Server
	client *http.Client
}

func newE2E(t *testing.T) *e2e {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run database tests")
	}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Chdir("../.."); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.Chdir(wd)
	})

	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	s, err := New(db)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	return &e2e{
		t: t, s: s, srv: srv, client: client,
	}
}

func (e *e2e) login(email string) (int64, []*http.Cookie) {
	e.t.Helper()

	var id int64
	err := e.s.db.QueryRow(
		`INSERT INTO users(name,email,password_hash) VALUES('Test User',$1,'x') RETURNING id`,
		email,
	).Scan(&id)
	if err != nil {
		e.t.Fatal(err)
	}

	e.t.Cleanup(func() {
		e.s.db.Exec(`DELETE FROM users WHERE id=$1`, id)
	})

	rec := httptest.NewRecorder()
	if err := e.s.createSession(rec, id); err != nil {
		e.t.Fatal(err)
	}

	cookies := append(
		rec.Result().Cookies(),
		&http.Cookie{Name: "connectai_csrf", Value: "tok"},
	)

	return id, cookies
}

func (e *e2e) do(method, path string, cookies []*http.Cookie, form url.Values) (*http.Response, string) {
	e.t.Helper()

	var body io.Reader

	if form != nil {
		form.Set("csrf_token", "tok")
		body = strings.NewReader(form.Encode())
	}

	req, err := http.NewRequest(method, e.srv.URL+path, body)
	if err != nil {
		e.t.Fatal(err)
	}

	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	for _, c := range cookies {
		req.AddCookie(c)
	}

	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}

	return resp, string(b)
}
