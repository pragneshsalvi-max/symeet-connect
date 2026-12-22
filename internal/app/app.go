package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type Server struct {
	db     *sql.DB
	router *gin.Engine
}

type createRequest struct {
	Recipient string `json:"recipient"`
	Message   string `json:"message"`
	Title     string `json:"title"`
}

func env(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}

func New() (*Server, error) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return nil, &configError{"DATABASE_URL is not configured"}
	}

	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}

	_, err = db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS meetings (
			id TEXT PRIMARY KEY,
			room TEXT NOT NULL,
			recipient TEXT NOT NULL,
			message TEXT NOT NULL,
			title TEXT NOT NULL,
			status TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL,
			expires_at TIMESTAMPTZ NOT NULL
		)
	`)
	if err != nil {
		db.Close()
		return nil, err
	}

	gin.SetMode(gin.ReleaseMode)
	r := gin.Default()
	r.Use(cors())

	r.Static("/assets", "./web")
	r.GET("/", func(c *gin.Context) {
		c.File("./web/index.html")
	})
	r.GET("/invite/:id", func(c *gin.Context) {
		c.File("./web/invite.html")
	})
	r.GET("/health", func(c *gin.Context) {
		key := strings.TrimSpace(os.Getenv("LIVEKIT_API_KEY"))
		secret := strings.TrimSpace(os.Getenv("LIVEKIT_API_SECRET"))
		livekitURL := strings.TrimSpace(os.Getenv("LIVEKIT_URL"))

		c.JSON(200, gin.H{
			"ok":                            true,
			"service":                       "symeet-connect",
			"livekit_api_key_configured":    key != "",
			"livekit_api_secret_configured": secret != "",
			"livekit_url_configured":        livekitURL != "",
		})
	})

	s := &Server{db: db, router: r}
	api := r.Group("/api")
	api.POST("/meetings", s.createMeeting)
	api.GET("/meetings", s.listMeetings)
	api.GET("/meetings/:id", s.getMeeting)
	api.POST("/meetings/:id/status", s.setStatus)
	api.POST("/meetings/:id/token", s.issueToken)
	api.POST("/meetings/:id/notify", s.notifyWhatsApp)

	return s, nil
}

type configError struct {
	message string
}

func (e *configError) Error() string {
	return e.message
}

func cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
		c.Header("Access-Control-Allow-Methods", "GET, POST, OPTIONS")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}

		c.Next()
	}
}

func (s *Server) Run(addr string) error {
	return s.router.Run(addr)
}

func (s *Server) createMeeting(c *gin.Context) {
	var req createRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "Invalid request"})
		return
	}

	req.Recipient = strings.TrimSpace(req.Recipient)
	req.Message = strings.TrimSpace(req.Message)
	req.Title = strings.TrimSpace(req.Title)

	if req.Recipient == "" || req.Message == "" {
		c.JSON(400, gin.H{"error": "Recipient and message are required"})
		return
	}

	if len(req.Recipient) > 32 || len(req.Message) > 4000 || len(req.Title) > 120 {
		c.JSON(400, gin.H{"error": "Input too long"})
		return
	}

	id := uuid.NewString()
	room := "symeet-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]

	ttl, _ := strconv.Atoi(env("INVITE_TTL_HOURS", "48"))
	if ttl < 1 || ttl > 168 {
		ttl = 48
	}

	now := time.Now().UTC()
	expires := now.Add(time.Duration(ttl) * time.Hour)

	if req.Title == "" {
		req.Title = "SyMeet video meeting"
	}

	_, err := s.db.Exec(`
		INSERT INTO meetings
		(id, room, recipient, message, title, status, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`,
		id, room, req.Recipient, req.Message,
		req.Title, "invited", now, expires,
	)

	if err != nil {
		c.JSON(500, gin.H{"error": "Could not save meeting"})
		return
	}

	base := strings.TrimRight(env("PUBLIC_BASE_URL", "https://symeet-connect.onrender.com"), "/")
	link := base + "/invite/" + id

	c.JSON(201, gin.H{
		"id":         id,
		"room":       room,
		"title":      req.Title,
		"message":    req.Message,
		"invite_url": link,
		"whatsapp_url": whatsappURL(
			req.Recipient,
			req.Message+"\n\nJoin video meeting: "+link,
		),
		"status":     "invited",
		"expires_at": expires,
	})
}

func whatsappURL(number, message string) string {
	n := strings.NewReplacer(
		"+", "",
		" ", "",
		"-", "",
		"(", "",
		")", "",
	).Replace(number)

	return "https://wa.me/" + n + "?text=" + url.QueryEscape(message)
}

func (s *Server) listMeetings(c *gin.Context) {
	rows, err := s.db.Query(`
		SELECT id, title, recipient, status, created_at, expires_at
		FROM meetings
		ORDER BY created_at DESC
		LIMIT 100
	`)

	if err != nil {
		c.JSON(500, gin.H{"error": "Database error"})
		return
	}
	defer rows.Close()

	out := []gin.H{}

	for rows.Next() {
		var id, title, recipient, status string
		var created, expires time.Time

		if rows.Scan(
			&id, &title, &recipient, &status,
			&created, &expires,
		) == nil {
			out = append(out, gin.H{
				"id":         id,
				"title":      title,
				"recipient":  recipient,
				"status":     status,
				"created_at": created,
				"expires_at": expires,
			})
		}
	}

	if err := rows.Err(); err != nil {
		c.JSON(500, gin.H{"error": "Database read failed"})
		return
	}

	c.JSON(200, out)
}

func (s *Server) getMeeting(c *gin.Context) {
	var id, room, recipient, message, title, status string
	var expires time.Time

	err := s.db.QueryRow(`
		SELECT id, room, recipient, message, title, status, expires_at
		FROM meetings
		WHERE id = $1
	`, c.Param("id")).Scan(
		&id, &room, &recipient, &message,
		&title, &status, &expires,
	)

	if err != nil {
		c.JSON(404, gin.H{"error": "Invitation not found"})
		return
	}

	if time.Now().After(expires) {
		c.JSON(410, gin.H{"error": "Invitation expired"})
		return
	}

	c.JSON(200, gin.H{
		"id":         id,
		"room":       room,
		"recipient":  recipient,
		"message":    message,
		"title":      title,
		"status":     status,
		"expires_at": expires,
	})
}

func (s *Server) setStatus(c *gin.Context) {
	var req struct {
		Status string `json:"status"`
	}

	if c.ShouldBindJSON(&req) != nil {
		c.JSON(400, gin.H{"error": "Invalid status"})
		return
	}

	allowed := map[string]bool{
		"ringing":  true,
		"accepted": true,
		"declined": true,
		"ended":    true,
	}

	if !allowed[req.Status] {
		c.JSON(400, gin.H{"error": "Unsupported status"})
		return
	}

	res, err := s.db.Exec(`
		UPDATE meetings SET status = $1 WHERE id = $2
	`, req.Status, c.Param("id"))

	if err != nil {
		c.JSON(500, gin.H{"error": "Update failed"})
		return
	}

	n, _ := res.RowsAffected()
	if n == 0 {
		c.JSON(404, gin.H{"error": "Meeting not found"})
		return
	}

	c.JSON(200, gin.H{"status": req.Status})
}

func (s *Server) issueToken(c *gin.Context) {
	var req struct {
		Identity string `json:"identity"`
	}

	if c.ShouldBindJSON(&req) != nil ||
		strings.TrimSpace(req.Identity) == "" {
		c.JSON(400, gin.H{"error": "Identity required"})
		return
	}

	var room string
	var expires time.Time

	err := s.db.QueryRow(`
		SELECT room, expires_at
		FROM meetings
		WHERE id = $1
	`, c.Param("id")).Scan(&room, &expires)

	if err != nil || time.Now().After(expires) {
		c.JSON(404, gin.H{"error": "Meeting unavailable"})
		return
	}

	key := os.Getenv("LIVEKIT_API_KEY")
	secret := os.Getenv("LIVEKIT_API_SECRET")

	if key == "" || secret == "" {
		c.JSON(503, gin.H{"error": "Video service is not configured"})
		return
	}

	now := time.Now()

	claims := jwt.MapClaims{
		"iss": key,
		"sub": req.Identity,
		"nbf": now.Unix(),
		"iat": now.Unix(),
		"exp": now.Add(2 * time.Hour).Unix(),
		"video": map[string]any{
			"roomJoin":       true,
			"room":           room,
			"canPublish":     true,
			"canSubscribe":   true,
			"canPublishData": true,
		},
	}

	t := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token, err := t.SignedString([]byte(secret))

	if err != nil {
		c.JSON(500, gin.H{"error": "Token creation failed"})
		return
	}

	c.JSON(200, gin.H{
		"token": token,
		"url":   env("LIVEKIT_URL", "ws://localhost:7880"),
		"room":  room,
	})
}

func jsonMarshal(v any) ([]byte, error) {
	return json.Marshal(v)
}

func (s *Server) notifyWhatsApp(c *gin.Context) {
	var req struct {
		Link string `json:"link"`
	}

	_ = c.ShouldBindJSON(&req)

	var number, message, title string

	err := s.db.QueryRow(`
		SELECT recipient, message, title
		FROM meetings
		WHERE id = $1
	`, c.Param("id")).Scan(&number, &message, &title)

	if err != nil {
		c.JSON(404, gin.H{"error": "Meeting not found"})
		return
	}

	link := strings.TrimSpace(req.Link)

	if link == "" {
		link = strings.TrimRight(env("PUBLIC_BASE_URL", "https://symeet-connect.onrender.com"), "/") + "/invite/" + c.Param("id")
	}

	phoneID := os.Getenv("WHATSAPP_PHONE_NUMBER_ID")
	access := os.Getenv("WHATSAPP_ACCESS_TOKEN")

	if phoneID == "" || access == "" {
		c.JSON(200, gin.H{
			"mode": "handoff",
			"whatsapp_url": whatsappURL(
				number, message+"\n\n"+title+"\n"+link,
			),
			"note": "WhatsApp will open with a prefilled message. Press Send in WhatsApp, or configure Cloud API for server-side delivery.",
		})
		return
	}

	version := env("WHATSAPP_GRAPH_VERSION", "v22.0")

	body := map[string]any{
		"messaging_product": "whatsapp",
		"to": strings.NewReplacer(
			"+", "", " ", "", "-", "",
		).Replace(number),
		"type": "text",
		"text": map[string]string{
			"body": message + "\n\n" + title + "\n" + link,
		},
	}

	payload, _ := jsonMarshal(body)

	httpReq, err := http.NewRequest(
		"POST",
		"https://graph.facebook.com/"+version+"/"+phoneID+"/messages",
		strings.NewReader(string(payload)),
	)

	if err != nil {
		c.JSON(500, gin.H{"error": "Could not create WhatsApp request"})
		return
	}

	httpReq.Header.Set("Authorization", "Bearer "+access)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(httpReq)

	if err != nil {
		c.JSON(502, gin.H{"error": "WhatsApp delivery failed"})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		c.JSON(502, gin.H{
			"error":  "WhatsApp API rejected message",
			"status": resp.StatusCode,
		})
		return
	}

	c.JSON(200, gin.H{
		"mode": "cloud_api",
		"sent": true,
	})
}
