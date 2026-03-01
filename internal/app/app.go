package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	_ "modernc.org/sqlite"

	"home-dashboard/internal/db"
)

type App struct {
	database *sql.DB
	router   *gin.Engine
	server   *http.Server
	queries  *db.Queries
}

type PageView struct {
	Pages      []db.Page
	ActivePage db.Page
	Links      []db.Link
	Query      string
}

func New() (*App, error) {
	database, err := openDB()
	if err != nil {
		return nil, err
	}

	queries := db.New(database)
	if err := seed(context.Background(), database, queries); err != nil {
		return nil, err
	}

	router := gin.Default()
	router.SetTrustedProxies(nil)
	router.Static("/static", "./static")

	tpl, err := loadTemplates()
	if err != nil {
		return nil, err
	}
	router.SetHTMLTemplate(tpl)

	app := &App{database: database, router: router, queries: queries}
	app.routes()
	app.server = &http.Server{
		Addr:              resolveAddr(),
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	return app, nil
}

func (a *App) Run() error {
	return a.server.ListenAndServe()
}

func (a *App) routes() {
	a.router.GET("/", a.handleRoot)

	a.router.GET("/pages/:id", a.handlePage)
	a.router.GET("/pages/:id/search", a.handleSearch)
	a.router.POST("/pages", a.handlePageCreate)
	a.router.GET("/pages/:id/edit", a.handlePageEdit)
	a.router.PUT("/pages/:id", a.handlePageUpdate)
	a.router.DELETE("/pages/:id", a.handlePageDelete)

	a.router.POST("/pages/:id/links", a.handleLinkCreate)
	a.router.GET("/pages/:id/links/new", a.handleLinkNew)

	a.router.GET("/links/:id", a.handleLinkCard)
	a.router.GET("/links/:id/edit", a.handleLinkEdit)
	a.router.PUT("/links/:id", a.handleLinkUpdate)
	a.router.DELETE("/links/:id", a.handleLinkDelete)
}

func (a *App) handleRoot(c *gin.Context) {
	pages, err := a.queries.ListPages(c.Request.Context())
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	if len(pages) == 0 {
		c.String(http.StatusInternalServerError, "no pages found")
		return
	}
	c.Redirect(http.StatusFound, fmt.Sprintf("/pages/%d", pages[0].ID))
}

func (a *App) handlePage(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}

	view, err := a.pageView(c.Request.Context(), id, "")
	if err != nil {
		a.renderPageError(c, err)
		return
	}

	c.HTML(http.StatusOK, "index.tmpl", view)
}

func (a *App) handleSearch(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}

	q := strings.TrimSpace(c.Query("q"))
	view, err := a.pageView(c.Request.Context(), id, q)
	if err != nil {
		a.renderPageError(c, err)
		return
	}

	c.HTML(http.StatusOK, "link_list.tmpl", view)
}

func (a *App) handlePageCreate(c *gin.Context) {
	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		name = "New Page"
	}

	ctx := c.Request.Context()
	pages, err := a.queries.ListPages(ctx)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	page, err := a.queries.CreatePage(ctx, db.CreatePageParams{
		Name:      name,
		SortOrder: int64(len(pages)+1) * 10,
	})
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	c.Redirect(http.StatusSeeOther, fmt.Sprintf("/pages/%d", page.ID))
}

func (a *App) handlePageEdit(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}

	ctx := c.Request.Context()
	page, err := a.queries.GetPage(ctx, id)
	if err != nil {
		c.String(http.StatusNotFound, "page not found")
		return
	}

	pages, err := a.queries.ListPages(ctx)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	c.HTML(http.StatusOK, "page_edit.tmpl", PageView{
		Pages:      pages,
		ActivePage: page,
	})
}

func (a *App) handlePageUpdate(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}

	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		c.String(http.StatusBadRequest, "name is required")
		return
	}

	ctx := c.Request.Context()
	if err := a.queries.UpdatePage(ctx, db.UpdatePageParams{Name: name, ID: id}); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	pages, err := a.queries.ListPages(ctx)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	c.HTML(http.StatusOK, "page_nav.tmpl", PageView{
		Pages:      pages,
		ActivePage: db.Page{ID: id, Name: name},
	})
}

func (a *App) handlePageDelete(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}

	ctx := c.Request.Context()
	tx, err := a.database.BeginTx(ctx, nil)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback()

	qtx := a.queries.WithTx(tx)
	if _, err := tx.ExecContext(ctx, "DELETE FROM links WHERE page_id = ?", id); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	if err := qtx.DeletePage(ctx, id); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	if err := tx.Commit(); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	pages, err := a.queries.ListPages(ctx)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	if len(pages) == 0 {
		page, err := a.queries.CreatePage(ctx, db.CreatePageParams{Name: "Home Lab", SortOrder: 10})
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.Header("HX-Redirect", fmt.Sprintf("/pages/%d", page.ID))
		return
	}

	c.Header("HX-Redirect", fmt.Sprintf("/pages/%d", pages[0].ID))
	c.Status(http.StatusOK)
}

func (a *App) handleLinkNew(c *gin.Context) {
	pid, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "invalid page id")
		return
	}

	c.HTML(http.StatusOK, "link_form.tmpl", struct{ PageID int64 }{PageID: pid})
}

func (a *App) handleLinkCreate(c *gin.Context) {
	pid, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "invalid page id")
		return
	}

	arg := db.CreateLinkParams{
		Name:      strings.TrimSpace(c.PostForm("name")),
		Url:       strings.TrimSpace(c.PostForm("url")),
		IconUrl:   strings.TrimSpace(c.PostForm("icon_url")),
		SortOrder: time.Now().Unix(),
		PageID:    sql.NullInt64{Int64: pid, Valid: true},
	}

	if arg.Name == "" || arg.Url == "" {
		c.String(http.StatusBadRequest, "name and url are required")
		return
	}

	if _, err := a.queries.CreateLink(c.Request.Context(), arg); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	view, err := a.pageView(c.Request.Context(), pid, "")
	if err != nil {
		a.renderPageError(c, err)
		return
	}

	c.HTML(http.StatusOK, "link_list.tmpl", view)
}

func (a *App) handleLinkCard(c *gin.Context) {
	link, ok := a.mustLink(c)
	if !ok {
		return
	}
	c.HTML(http.StatusOK, "link_card.tmpl", link)
}

func (a *App) handleLinkEdit(c *gin.Context) {
	link, ok := a.mustLink(c)
	if !ok {
		return
	}
	c.HTML(http.StatusOK, "edit_form.tmpl", link)
}

func (a *App) handleLinkUpdate(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}

	arg := db.UpdateLinkParams{
		ID:      id,
		Name:    strings.TrimSpace(c.PostForm("name")),
		Url:     strings.TrimSpace(c.PostForm("url")),
		IconUrl: strings.TrimSpace(c.PostForm("icon_url")),
	}

	if err := validateUpdate(arg); err != nil {
		c.String(http.StatusBadRequest, err.Error())
		return
	}

	if err := a.queries.UpdateLink(c.Request.Context(), arg); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	link, err := a.queries.GetLink(c.Request.Context(), id)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	c.HTML(http.StatusOK, "link_card.tmpl", link)
}

func (a *App) handleLinkDelete(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}

	if err := a.queries.DeleteLink(c.Request.Context(), id); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	c.Status(http.StatusOK)
}

func (a *App) mustLink(c *gin.Context) (db.Link, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "invalid id")
		return db.Link{}, false
	}

	link, err := a.queries.GetLink(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			c.String(http.StatusNotFound, "link not found")
			return db.Link{}, false
		}
		c.String(http.StatusInternalServerError, err.Error())
		return db.Link{}, false
	}

	return link, true
}

func validateUpdate(arg db.UpdateLinkParams) error {
	switch {
	case arg.Name == "":
		return errors.New("name is required")
	case arg.Url == "":
		return errors.New("url is required")
	}

	return nil
}

func faviconDomain(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func (a *App) pageView(ctx context.Context, pageID int64, query string) (PageView, error) {
	page, err := a.queries.GetPage(ctx, pageID)
	if err != nil {
		return PageView{}, err
	}

	pages, err := a.queries.ListPages(ctx)
	if err != nil {
		return PageView{}, err
	}

	var links []db.Link
	if query == "" {
		links, err = a.queries.ListLinksByPage(ctx, sql.NullInt64{Int64: pageID, Valid: true})
	} else {
		pattern := "%" + query + "%"
		links, err = a.queries.SearchLinks(ctx, db.SearchLinksParams{
			PageID: sql.NullInt64{Int64: pageID, Valid: true},
			Name:   pattern,
			Url:    pattern,
		})
	}
	if err != nil {
		return PageView{}, err
	}

	return PageView{
		Pages:      pages,
		ActivePage: page,
		Links:      links,
		Query:      query,
	}, nil
}

func (a *App) renderPageError(c *gin.Context, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		c.String(http.StatusNotFound, "page not found")
		return
	}
	c.String(http.StatusInternalServerError, err.Error())
}

func openDB() (*sql.DB, error) {
	if err := os.MkdirAll("var", 0o755); err != nil {
		return nil, err
	}

	database, err := sql.Open("sqlite", filepath.ToSlash(filepath.Join("var", "dashboard.db")))
	if err != nil {
		return nil, err
	}

	if _, err := database.Exec("PRAGMA foreign_keys = ON"); err != nil {
		return nil, err
	}

	schema, err := os.ReadFile("db/schema.sql")
	if err != nil {
		return nil, err
	}

	if _, err := database.Exec(string(schema)); err != nil {
		return nil, err
	}

	var hasPageID bool
	var hasIconURL bool
	var hasLegacyColumns bool
	rows, err := database.Query("PRAGMA table_info(links)")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dfltValue sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dfltValue, &pk); err != nil {
			return nil, err
		}
		if name == "page_id" {
			hasPageID = true
		}
		if name == "icon_url" {
			hasIconURL = true
		}
		if name == "category" || name == "description" || name == "accent" || name == "health" {
			hasLegacyColumns = true
		}
	}
	if !hasPageID {
		if _, err := database.Exec("ALTER TABLE links ADD COLUMN page_id INTEGER REFERENCES pages(id)"); err != nil {
			return nil, err
		}
	}
	if !hasIconURL && !hasLegacyColumns {
		if _, err := database.Exec("ALTER TABLE links ADD COLUMN icon_url TEXT NOT NULL DEFAULT ''"); err != nil {
			return nil, err
		}
	}
	if hasLegacyColumns {
		if _, err := database.Exec(`
			CREATE TABLE IF NOT EXISTS links_new (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				name TEXT NOT NULL,
				url TEXT NOT NULL,
				icon_url TEXT NOT NULL DEFAULT '',
				sort_order INTEGER NOT NULL DEFAULT 0,
				page_id INTEGER REFERENCES pages(id),
				created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
				updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
			)
		`); err != nil {
			return nil, err
		}
		if _, err := database.Exec(`
			INSERT INTO links_new (id, name, url, icon_url, sort_order, page_id, created_at, updated_at)
			SELECT id, name, url, '', sort_order, page_id, created_at, updated_at
			FROM links
		`); err != nil {
			return nil, err
		}
		if _, err := database.Exec(`DROP TABLE links`); err != nil {
			return nil, err
		}
		if _, err := database.Exec(`ALTER TABLE links_new RENAME TO links`); err != nil {
			return nil, err
		}
	}

	return database, nil
}

func seed(ctx context.Context, database *sql.DB, queries *db.Queries) error {
	pageCount, err := queries.CountPages(ctx)
	if err != nil {
		return err
	}

	var defaultPageID int64
	if pageCount == 0 {
		page, err := queries.CreatePage(ctx, db.CreatePageParams{Name: "Home Lab", SortOrder: 0})
		if err != nil {
			return err
		}
		defaultPageID = page.ID
	}

	if defaultPageID == 0 {
		pages, err := queries.ListPages(ctx)
		if err != nil {
			return err
		}
		if len(pages) > 0 {
			defaultPageID = pages[0].ID
		}
	}

	if defaultPageID != 0 {
		if _, err := database.ExecContext(ctx, "UPDATE links SET page_id = ? WHERE page_id IS NULL", defaultPageID); err != nil {
			return err
		}
	}

	count, err := queries.CountLinks(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	seeds := []struct {
		name string
		url  string
		sort int
	}{
		{"Home Assistant", "http://homeassistant.local:8123", 10},
		{"Synology NAS", "http://nas.local:5000", 20},
		{"Frigate NVR", "http://frigate.local:5000", 30},
		{"UniFi Gateway", "https://unifi.local", 40},
		{"Pi-hole", "http://pihole.local/admin", 50},
		{"Proxmox", "https://proxmox.local:8006", 60},
	}

	for _, s := range seeds {
		if _, err := queries.CreateLink(ctx, db.CreateLinkParams{
			Name:      s.name,
			Url:       s.url,
			IconUrl:   "",
			SortOrder: int64(s.sort),
			PageID:    sql.NullInt64{Int64: defaultPageID, Valid: true},
		}); err != nil {
			return err
		}
	}

	return nil
}

func loadTemplates() (*template.Template, error) {
	return template.New("").Funcs(template.FuncMap{
		"faviconDomain": faviconDomain,
	}).ParseFiles(
		"templates/index.tmpl",
		"templates/partials/link_card.tmpl",
		"templates/partials/edit_form.tmpl",
		"templates/partials/link_form.tmpl",
		"templates/partials/link_list.tmpl",
		"templates/partials/page_nav.tmpl",
		"templates/partials/page_edit.tmpl",
	)
}

func resolveAddr() string {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	return fmt.Sprintf(":%s", port)
}
