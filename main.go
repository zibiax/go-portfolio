package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/google/go-github/v35/github"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
)

type Project struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	URL         string    `json:"url"`
	Language    string    `json:"language"`
	Topics      []string  `json:"topics"`
	Stars       int       `json:"stars"`
	LastUpdated time.Time `json:"lastUpdated"`
}

// projectsPerPage is how many GitHub repositories are fetched per request.
// The front page loads one page at a time behind a "Load more" button.
const projectsPerPage = 15

// GitHub is asked at most once per page per projectsCacheTTL, however often
// /projects is hit, so traffic can't use up the token's hourly rate limit.
// Pages past maxProjectsPage are refused, which keeps the number of distinct
// cache entries (and so GitHub calls) bounded.
const (
	projectsCacheTTL = 15 * time.Minute
	maxProjectsPage  = 20
)

type cachedProjectsPage struct {
	page    ProjectsPage
	fetched time.Time
}

var (
	projectsCacheMu sync.Mutex
	projectsCache   = map[int]cachedProjectsPage{}
)

// getCachedGithubProjects serves a page from the cache while it's fresh. When
// the refresh fails (GitHub down, rate limited) it keeps serving the stale
// copy rather than an error. The lock is held across the fetch so a burst of
// requests on an expired page triggers one GitHub call, not one each.
func getCachedGithubProjects(page int) (ProjectsPage, error) {
	projectsCacheMu.Lock()
	defer projectsCacheMu.Unlock()

	cached, ok := projectsCache[page]
	if ok && time.Since(cached.fetched) < projectsCacheTTL {
		return cached.page, nil
	}

	fresh, err := getGithubProjects(page)
	if err != nil {
		if ok {
			log.Printf("GitHub projects page %d: %v (serving cached copy)", page, err)
			return cached.page, nil
		}
		return ProjectsPage{}, err
	}

	projectsCache[page] = cachedProjectsPage{page: fresh, fetched: time.Now()}
	return fresh, nil
}

type ProjectsPage struct {
	Projects []Project `json:"projects"`
	Page     int       `json:"page"`
	HasMore  bool      `json:"hasMore"`
}

func getProjectData(repo *github.Repository) Project {
	return Project{
		Name:        repo.GetName(),
		Description: repo.GetDescription(),
		URL:         repo.GetHTMLURL(),
		Language:    repo.GetLanguage(),
		Topics:      repo.Topics,
		Stars:       repo.GetStargazersCount(),
		LastUpdated: repo.GetPushedAt().Time,
	}
}

func main() {
	genHash := flag.String("genhash", "", "print a bcrypt hash of the given password (for ADMIN_PASSWORD_HASH) and exit")
	flag.Parse()

	if *genHash != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(*genHash), bcrypt.DefaultCost)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(string(hash))
		return
	}

	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		log.Println("Warning: GITHUB_TOKEN is not set")
	}

	if os.Getenv("ADMIN_USERNAME") == "" || os.Getenv("ADMIN_PASSWORD_HASH") == "" {
		log.Println("Warning: ADMIN_USERNAME / ADMIN_PASSWORD_HASH not set, admin login will always fail")
	}

	dbPath := os.Getenv("BLOG_DB_PATH")
	if dbPath == "" {
		dbPath = "data/blog.db"
	}
	if err := initDB(dbPath); err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer db.Close()

	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", handleIndex)
	mux.HandleFunc("GET /projects", handleProjects)
	mux.HandleFunc("GET /status", handleStatus)
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "robots.txt")
	})

	mux.HandleFunc("GET /blog", handleBlogList)
	mux.HandleFunc("GET /blog/{slug}", handleBlogPost)

	mux.HandleFunc("GET /login", handleLoginPage)
	mux.HandleFunc("POST /login", handleLoginSubmit)
	mux.HandleFunc("POST /logout", handleLogout)

	mux.HandleFunc("GET /admin", requireAuth(handleAdminDashboard))
	mux.HandleFunc("GET /admin/posts/new", requireAuth(handleAdminPostNewForm))
	mux.HandleFunc("POST /admin/posts/new", requireAuth(handleAdminPostNewSubmit))
	mux.HandleFunc("GET /admin/posts/{id}/edit", requireAuth(handleAdminPostEditForm))
	mux.HandleFunc("POST /admin/posts/{id}/edit", requireAuth(handleAdminPostEditSubmit))
	mux.HandleFunc("POST /admin/posts/{id}/delete", requireAuth(handleAdminPostDelete))

	mux.HandleFunc("/", handleNotFound)

	log.Println("Server starting on :5000")
	log.Fatal(http.ListenAndServe(":5000", mux))
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	tmpl, err := template.ParseFiles("templates/index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	tmpl.Execute(w, map[string]any{"Services": services})
}

func handleNotFound(w http.ResponseWriter, r *http.Request) {
	tmpl, err := template.ParseFiles("templates/404.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNotFound)
	tmpl.Execute(w, nil)
}

func handleProjects(w http.ResponseWriter, r *http.Request) {
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxProjectsPage {
			http.Error(w, fmt.Sprintf("page must be between 1 and %d", maxProjectsPage), http.StatusBadRequest)
			return
		}
		page = n
	}

	result, err := getCachedGithubProjects(page)
	if err != nil {
		log.Printf("GitHub projects page %d: %v", page, err)
		http.Error(w, "couldn't load projects from GitHub", http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func getGithubProjects(page int) (ProjectsPage, error) {
	result := ProjectsPage{Projects: []Project{}, Page: page}

	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		return result, nil
	}

	ctx := context.Background()
	ts := oauth2.StaticTokenSource(
		&oauth2.Token{AccessToken: token},
	)
	tc := oauth2.NewClient(ctx, ts)
	client := github.NewClient(tc)

	opts := &github.RepositoryListOptions{
		ListOptions: github.ListOptions{PerPage: projectsPerPage, Page: page},
		Visibility:  "public",
		Affiliation: "owner",
		// "pushed" (last commit) rather than "updated" (any metadata change),
		// so the first page holds the most recently worked-on repositories.
		Sort:      "pushed",
		Direction: "desc",
	}

	repos, resp, err := client.Repositories.List(ctx, "", opts)
	if err != nil {
		return ProjectsPage{}, err
	}

	for _, repo := range repos {
		if !repo.GetPrivate() {
			result.Projects = append(result.Projects, getProjectData(repo))
		}
	}
	result.HasMore = resp != nil && resp.NextPage != 0

	return result, nil
}
