// Package server builds the Fiber HTTP application.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"github.com/gofiber/fiber/v3/middleware/helmet"
	"github.com/gofiber/fiber/v3/middleware/requestid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/admin"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/buildinfo"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/engagement"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/internalapi"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/media"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/oauth"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/posts"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/search"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/wallet"
)

const (
	bodyLimit   = 11 << 20 // 11 MiB: 10 MB image upload + multipart overhead (REQUIREMENT §8.2)
	pingTimeout = 2 * time.Second
)

// Pinger is the database dependency needed by the readiness probe.
type Pinger interface {
	Ping(ctx context.Context) error
}

type errorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

type errorEnvelope struct {
	Error errorDetail `json:"error"`
}

type statusResponse struct {
	Status string `json:"status"`
}

type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version,omitempty"`
	Commit  string `json:"commit,omitempty"`
}

// New builds the Fiber application with middleware, routes, and error handling.
func New(cfg config.Config, pool *pgxpool.Pool, logger *slog.Logger) *fiber.App {
	var pinger Pinger
	var authSvc *auth.Service
	if pool != nil {
		pinger = pool
		authSvc = auth.NewService(cfg, pool)
	}
	return newApp(cfg, pinger, authSvc, logger)
}

func newApp(cfg config.Config, db Pinger, authSvc *auth.Service, logger *slog.Logger) *fiber.App {
	if logger == nil {
		logger = slog.Default()
	}

	app := fiber.New(fiber.Config{
		BodyLimit:    bodyLimit,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
		ErrorHandler: errorHandler(logger),
	})

	app.Use(requestid.New())
	app.Use(helmet.New())
	app.Use(cors.New(cors.Config{
		AllowOrigins:     cfg.AllowedOrigins,
		AllowCredentials: true,
		AllowMethods: []string{
			fiber.MethodGet, fiber.MethodPost, fiber.MethodPut,
			fiber.MethodPatch, fiber.MethodDelete, fiber.MethodOptions,
		},
		AllowHeaders:  []string{fiber.HeaderContentType, fiber.HeaderAuthorization, fiber.HeaderXRequestID},
		ExposeHeaders: []string{fiber.HeaderXRequestID},
		MaxAge:        600,
	}))
	app.Use(requestLogger(logger))
	app.Use(recoverPanic(logger))

	app.Get("/healthz", healthz)
	app.Get("/readyz", readyz(db))
	app.Get("/api/v1/health", apiHealth)
	if authSvc != nil {
		authSvc.Register(app)
		if pool, ok := db.(*pgxpool.Pool); ok {
			posts.NewService(pool, authSvc).Register(app)
			engagement.NewService(pool, authSvc).Register(app)
			admin.NewService(pool, authSvc).Register(app)
			search.NewService(pool).Register(app)
			wallet.NewService(pool, authSvc, cfg.AuthEncryptionKey).
				WithPayoutEncryptionKey(cfg.PayoutEncryptionKey).Register(app)
			storage, err := media.NewStorage(cfg)
			if err != nil {
				logger.Error("media storage init failed", slog.String("error", err.Error()))
			}
			mediaSvc := media.NewService(pool, authSvc, storage, map[string]string{
				"r2": cfg.R2PublicBaseURL, "b2": cfg.B2PublicBaseURL,
			})
			mediaSvc.Register(app)
			internalapi.NewService(pool, cfg.InternalAPIToken, cfg.OfficialAIUsername, mediaSvc).Register(app)
			webOrigin := ""
			if len(cfg.AllowedOrigins) > 0 {
				webOrigin = cfg.AllowedOrigins[0]
			}
			oauth.NewService(pool, authSvc, cfg.BaseURL, webOrigin, cfg.InternalAPIToken).Register(app)
		}
	}

	return app
}

func healthz(c fiber.Ctx) error {
	return c.JSON(statusResponse{Status: "ok"})
}

func readyz(db Pinger) fiber.Handler {
	return func(c fiber.Ctx) error {
		if db == nil {
			return writeError(c, fiber.StatusServiceUnavailable, "not_ready", "Service not ready")
		}
		ctx, cancel := context.WithTimeout(c.Context(), pingTimeout)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			return writeError(c, fiber.StatusServiceUnavailable, "not_ready", "Service not ready")
		}
		return c.JSON(statusResponse{Status: "ok"})
	}
}

func apiHealth(c fiber.Ctx) error {
	version, commit := buildinfo.Resolve()
	return c.JSON(healthResponse{Status: "ok", Version: version, Commit: commit})
}

func writeError(c fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(errorEnvelope{
		Error: errorDetail{
			Code:      code,
			Message:   message,
			RequestID: requestid.FromContext(c),
		},
	})
}

func errorHandler(logger *slog.Logger) fiber.ErrorHandler {
	return func(c fiber.Ctx, err error) error {
		status := fiber.StatusInternalServerError
		var fe *fiber.Error
		if errors.As(err, &fe) && fe.Code >= 400 && fe.Code <= 599 {
			status = fe.Code
		} else {
			logger.Error("unhandled request error",
				slog.String("request_id", requestid.FromContext(c)),
				slog.String("error_type", fmt.Sprintf("%T", err)),
			)
		}

		code, message := errorForStatus(status)
		return writeError(c, status, code, message)
	}
}

func errorForStatus(status int) (code, message string) {
	message = http.StatusText(status)
	switch status {
	case fiber.StatusBadRequest:
		code = "bad_request"
	case fiber.StatusUnauthorized:
		code = "unauthorized"
	case fiber.StatusForbidden:
		code = "forbidden"
	case fiber.StatusNotFound:
		code = "not_found"
	case fiber.StatusMethodNotAllowed:
		code = "method_not_allowed"
	case fiber.StatusRequestEntityTooLarge:
		code = "payload_too_large"
	case fiber.StatusUnsupportedMediaType:
		code = "unsupported_media_type"
	case fiber.StatusTooManyRequests:
		code = "rate_limited"
	default:
		code = "internal_error"
		if status < 500 {
			code = "request_error"
		}
	}
	if message == "" {
		message = "Request failed"
	}
	return code, message
}

func requestLogger(logger *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		start := time.Now()
		err := c.Next()

		status := c.Response().StatusCode()
		if err != nil {
			status = statusForError(err)
		}
		level := slog.LevelInfo
		switch {
		case status >= 500:
			level = slog.LevelError
		case status >= 400:
			level = slog.LevelWarn
		}
		logger.LogAttrs(c.Context(), level, "request",
			slog.String("method", c.Method()),
			slog.String("path", c.Path()),
			slog.Int("status", status),
			slog.Int64("latency_ms", time.Since(start).Milliseconds()),
			slog.String("request_id", requestid.FromContext(c)),
		)
		return err
	}
}

func statusForError(err error) int {
	var fe *fiber.Error
	if errors.As(err, &fe) {
		return fe.Code
	}
	return fiber.StatusInternalServerError
}

func recoverPanic(logger *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) (err error) {
		defer func() {
			if r := recover(); r != nil {
				// Never log panic values: they may contain secrets.
				logger.Error("panic recovered",
					slog.String("request_id", requestid.FromContext(c)),
					slog.String("panic_type", fmt.Sprintf("%T", r)),
					slog.String("stack", string(debug.Stack())),
				)
				err = writeError(c, fiber.StatusInternalServerError, "internal_error", "Internal server error")
			}
		}()
		return c.Next()
	}
}
