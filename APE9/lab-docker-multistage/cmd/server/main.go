package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/lib/pq"
)

// Variables inyectadas en tiempo de compilación mediante -ldflags (ARG -> Go).
var (
	version   = "dev"
	buildDate = "unknown"
)

type Task struct {
	ID        int       `json:"id"`
	Title     string    `json:"title"`
	Done      bool      `json:"done"`
	CreatedAt time.Time `json:"created_at"`
}

type Server struct {
	db       *sql.DB
	logger   *slog.Logger
	greeting string
	env      string
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func getEnv(key, fallback string) string {
	if val, ok := os.LookupEnv(key); ok && strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val)
	}
	return fallback
}

func parseLogLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func buildDSN() string {
	host := getEnv("DB_HOST", "localhost")
	port := getEnv("DB_PORT", "5432")
	name := getEnv("DB_NAME", "tareas_db")
	user := getEnv("DB_USER", "tareas_user")
	pass := getEnv("DB_PASSWORD", "")
	sslMode := getEnv("DB_SSLMODE", "disable")

	q := url.Values{}
	q.Set("sslmode", sslMode)

	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, pass),
		Host:     net.JoinHostPort(host, port),
		Path:     "/" + name,
		RawQuery: q.Encode(),
	}
	return u.String()
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.logger.Info("http_request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	dbStatus := "connected"
	if err := s.db.PingContext(ctx); err != nil {
		dbStatus = "disconnected"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"service":     "tareas-api",
		"version":     version,
		"build_date":  buildDate,
		"environment": s.env,
		"greeting":    s.greeting,
		"db_status":   dbStatus,
	})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := s.db.PingContext(ctx); err != nil {
		s.logger.Warn("db_ping_failed", "error", err.Error())
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status":   "unavailable",
			"database": "disconnected",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ready",
		"database": "connected",
	})
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, title, done, created_at FROM tasks ORDER BY id ASC`,
	)
	if err != nil {
		s.logger.Error("query_tasks_failed", "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "error al consultar tareas"})
		return
	}
	defer rows.Close()

	tasks := make([]Task, 0)
	for rows.Next() {
		var t Task
		if err := rows.Scan(&t.ID, &t.Title, &t.Done, &t.CreatedAt); err != nil {
			s.logger.Error("scan_task_failed", "error", err.Error())
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "error al leer registro"})
			return
		}
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "error al iterar tareas"})
		return
	}

	writeJSON(w, http.StatusOK, tasks)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id inválido"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	var t Task
	err = s.db.QueryRowContext(ctx,
		`SELECT id, title, done, created_at FROM tasks WHERE id = $1`, id,
	).Scan(&t.ID, &t.Title, &t.Done, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "tarea no encontrada"})
		return
	}
	if err != nil {
		s.logger.Error("get_task_failed", "id", id, "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "error al obtener tarea"})
		return
	}

	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	defer r.Body.Close()

	var input struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	title := strings.TrimSpace(input.Title)
	if title == "" || len([]rune(title)) > 200 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "title es obligatorio (1-200 caracteres)"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	var t Task
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO tasks (title) VALUES ($1) RETURNING id, title, done, created_at`,
		title,
	).Scan(&t.ID, &t.Title, &t.Done, &t.CreatedAt)
	if err != nil {
		s.logger.Error("insert_task_failed", "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "error al crear tarea"})
		return
	}

	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id inválido"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	defer r.Body.Close()

	var input struct {
		Title *string `json:"title"`
		Done  *bool   `json:"done"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	if input.Title == nil && input.Done == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enviar al menos 'title' o 'done'"})
		return
	}
	if input.Title != nil {
		trimmed := strings.TrimSpace(*input.Title)
		if trimmed == "" || len([]rune(trimmed)) > 200 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "title inválido (1-200 caracteres)"})
			return
		}
		input.Title = &trimmed
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	var t Task
	err = s.db.QueryRowContext(ctx,
		`UPDATE tasks
		 SET title = COALESCE($1::varchar, title),
		     done  = COALESCE($2::boolean, done)
		 WHERE id = $3
		 RETURNING id, title, done, created_at`,
		input.Title, input.Done, id,
	).Scan(&t.ID, &t.Title, &t.Done, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "tarea no encontrada"})
		return
	}
	if err != nil {
		s.logger.Error("update_task_failed", "id", id, "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "error al actualizar tarea"})
		return
	}

	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id inválido"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	res, err := s.db.ExecContext(ctx, `DELETE FROM tasks WHERE id = $1`, id)
	if err != nil {
		s.logger.Error("delete_task_failed", "id", id, "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "error al eliminar tarea"})
		return
	}
	affected, err := res.RowsAffected()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "error al verificar eliminación"})
		return
	}
	if affected == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "tarea no encontrada"})
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func main() {
	defaultPort := getEnv("APP_PORT", "8080")
	portFlag := flag.String("port", defaultPort, "Puerto TCP de escucha HTTP")
	greetingFlag := flag.String("greeting", "API REST Multicapa", "Mensaje expuesto en /health (demostración CMD vs ENTRYPOINT)")
	versionFlag := flag.Bool("version", false, "Muestra versión/fecha de build y finaliza")
	healthcheckFlag := flag.Bool("healthcheck", false, "Ejecuta comprobación local contra /health y sale con código 0 o 1")
	flag.Parse()

	if *versionFlag {
		fmt.Printf("tareas-api version=%s build_date=%s\n", version, buildDate)
		return
	}

	if *healthcheckFlag {
		client := &http.Client{Timeout: 3 * time.Second}
		resp, err := client.Get("http://127.0.0.1:" + *portFlag + "/health")
		if err != nil {
			fmt.Fprintf(os.Stderr, "healthcheck error: %v\n", err)
			os.Exit(1)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			fmt.Fprintf(os.Stderr, "healthcheck HTTP status inesperado: %d\n", resp.StatusCode)
			os.Exit(1)
		}
		return
	}

	appEnv := getEnv("APP_ENV", "production")
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: parseLogLevel(getEnv("LOG_LEVEL", "info")),
	}))

	db, err := sql.Open("postgres", buildDSN())
	if err != nil {
		logger.Error("db_open_failed", "error", err.Error())
		os.Exit(1)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	srv := &Server{
		db:       db,
		logger:   logger,
		greeting: *greetingFlag,
		env:      appEnv,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", srv.handleHealth)
	mux.HandleFunc("GET /ready", srv.handleReady)
	mux.HandleFunc("GET /tasks", srv.handleListTasks)
	mux.HandleFunc("POST /tasks", srv.handleCreateTask)
	mux.HandleFunc("GET /tasks/{id}", srv.handleGetTask)
	mux.HandleFunc("PATCH /tasks/{id}", srv.handleUpdateTask)
	mux.HandleFunc("DELETE /tasks/{id}", srv.handleDeleteTask)

	httpSrv := &http.Server{
		Addr:              ":" + *portFlag,
		Handler:           srv.withLogging(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("server_starting",
			"addr", httpSrv.Addr,
			"env", appEnv,
			"version", version,
			"build_date", buildDate,
			"greeting", *greetingFlag,
			"pid", os.Getpid(),
		)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		logger.Error("server_failed", "error", err.Error())
		os.Exit(1)
	case <-ctx.Done():
		logger.Info("shutdown_signal_received", "signal", "SIGINT/SIGTERM")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful_shutdown_error", "error", err.Error())
	}
	if err := db.Close(); err != nil {
		logger.Error("db_close_error", "error", err.Error())
	}
	logger.Info("server_stopped")
}