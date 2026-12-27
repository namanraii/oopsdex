package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// fakeGitHub answers like GitHub, with 102 commits on two pages.
func fakeGitHub(t *testing.T) github {
	t.Helper()
	const png = "\x89PNG\r\n\x1a\n"
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	author := func(name, kind string) string {
		return fmt.Sprintf(`{"sha":"commit of %s","author":{"login":%q,"type":%q,"avatar_url":"%s/picture?v=4"}}`, name, name, kind, server.URL)
	}
	mux.HandleFunc("/api/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("the question to GitHub has no token")
		}
		fmt.Fprint(w, `{"tag_name":"v9.8.7"}`)
	})
	mux.HandleFunc("/api/commits", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			first := []string{author("ana", "User"), `{"author":null}`, author("helper[bot]", "Bot"), author("../evil", "User")}
			fmt.Fprint(w, "["+strings.Join(first, ",")+strings.Repeat(","+author("ben", "User"), 96)+"]")
			return
		}
		fmt.Fprint(w, "["+author("ana", "User")+","+author("Cem", "User")+"]")
	})
	mux.HandleFunc("/api/issues", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("labels") != "help wanted" || q.Get("state") != "open" {
			t.Errorf("it must only ask for open tasks that want help: %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `[
			{"number": 9, "title": "Small task: oopsdex redact --keep", "html_url": "https://github.com/x/9", "body": "**Size:** small. **You should know:** Go, a little.\n\n## Why", "labels": [{"name": "go"}]},
			{"number": 8, "title": "Medium task: a Docker image", "html_url": "https://github.com/x/8", "body": "**You should know:** [Docker](https://docker.com) and `+"`compose.yml`"+`.", "labels": []},
			{"number": 7, "title": "Small task: taken <b>", "html_url": "https://github.com/x/7", "body": "", "assignees": [{"login": "ana"}], "labels": []},
			{"number": 6, "title": "Add error: Could not resolve host", "html_url": "https://github.com/x/6", "body": "", "labels": [{"name": "new error"}]},
			{"number": 5, "title": "Add security check: A token in localStorage", "html_url": "https://github.com/x/5", "body": "", "labels": [{"name": "new security check"}]},
			{"number": 4, "title": "Add a feature", "html_url": "https://github.com/x/4", "body": "", "labels": [], "pull_request": {}}]`)
	})
	mux.HandleFunc("/picture", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the token must not go to the server of the pictures")
		}
		fmt.Fprint(w, png)
	})
	return github{server.URL + "/api", "secret"}
}

func TestPeople(t *testing.T) {
	g := fakeGitHub(t)
	people, made, files, err := g.people()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range people {
		names = append(names, p.Name)
	}
	if got := strings.Join(names, " "); got != "ben ana Cem" {
		t.Errorf("got %q, want the most active first, without bots and wrong names", got)
	}

	s, err := load(os.DirFS(".."), testURL)
	if err != nil {
		t.Fatal(err)
	}
	s.People, s.pictures = people, files
	s.addAuthors(map[string]string{
		"handbook/" + s.Errors[0].Path + ".md": "commit of ana",
		"handbook/" + s.Errors[1].Path + ".md": "commit of helper[bot]",
	}, made)
	built, err := s.build()
	if err != nil {
		t.Fatal(err)
	}
	page := string(built["index.html"])
	for _, want := range []string{`href="https://github.com/ana"`, `src="people/ana.png"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the start page has no %s", want)
		}
	}
	for i, want := range []bool{true, false, false} { // ana, a bot, and nobody
		page := string(built[s.Errors[i].Path+"/index.html"])
		if strings.Contains(page, `Added by <a href="https://github.com/ana">`) != want || strings.Contains(page, "Added by") != want {
			t.Errorf("%s: it should say who added it: %v", s.Errors[i].Path, want)
		}
	}
	if len(built["people/ana.png"]) == 0 {
		t.Error("the picture isn't on our website")
	}
}

func TestVersion(t *testing.T) {
	if got, err := fakeGitHub(t).version(); got != "v9.8.7" || err != nil {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := (github{api: fakeGitHub(t).api + "/wrong"}).version(); err == nil {
		t.Error("a wrong answer from GitHub must stop the build")
	}
}

func TestTasks(t *testing.T) {
	tasks, err := fakeGitHub(t).tasks()
	if err != nil {
		t.Fatal(err)
	}
	want := []task{
		{9, "oopsdex redact --keep", "https://github.com/x/9", "small", "code", "Go, a little.", false},
		{8, "a Docker image", "https://github.com/x/8", "medium", "code", "Docker and compose.yml.", false},
		{7, "taken <b>", "https://github.com/x/7", "small", "code", "", true},
		{6, "Could not resolve host", "https://github.com/x/6", "", "error", "", false},
		{5, "A token in localStorage", "https://github.com/x/5", "", "check", "", false},
	}
	if fmt.Sprint(tasks) != fmt.Sprint(want) {
		t.Errorf("got  %v\nwant %v", tasks, want)
	}

	s, err := load(os.DirFS(".."), testURL)
	if err != nil {
		t.Fatal(err)
	}
	s.Tasks = tasks
	built, err := s.build()
	if err != nil {
		t.Fatal(err)
	}
	page := string(built["contribute/index.html"])
	for _, want := range []string{"Your first pull request", `href="https://github.com/x/9"`, "oopsdex redact --keep<small>You should know: Go, a little.</small>",
		"Bigger tasks", "a Docker image", "Add an error you solved", "Could not resolve host", "1 error is waiting", "Add a security check",
		"1 more task is taken right now"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	if strings.Contains(page, "taken &lt;b&gt;") || strings.Contains(page, "Add a feature") {
		t.Error("a taken task or a pull request is on the page")
	}

	s.Tasks = nil // without the internet, the page links to the tasks on GitHub
	built, _ = s.build()
	if page := string(built["contribute/index.html"]); !strings.Contains(page, "The open tasks are <a") || strings.Contains(page, "Your first pull request") {
		t.Error("without tasks, the page must link to GitHub")
	}
}
