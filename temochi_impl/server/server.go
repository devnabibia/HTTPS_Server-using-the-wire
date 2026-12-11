package server

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"strings"

	tenpoHttp "github.com/bagusbpg/tenpo/kikai/http"
	tenpoSql "github.com/bagusbpg/tenpo/kikai/sql"
	"github.com/bagusbpg/tenpo/temochi"
	"github.com/bagusbpg/tenpo/temochi_impl/config"
	"github.com/bagusbpg/tenpo/temochi_impl/handler"
	"github.com/bagusbpg/tenpo/temochi_impl/repository"
	"github.com/bagusbpg/tenpo/temochi_impl/service"
	"github.com/go-playground/validator/v10"
)

type component struct {
	config *config.Config
	server *tenpoHttp.Server
	db     *sql.DB
}

func New() *component {
	return &component{}
}

func (ths *component) Init(appConfig interface{}) error {
	ths.config = appConfig.(*config.Config)
	// Environment variables override file-based database settings. Production
	// credentials must be supplied by the deployment secret manager.
	applyEnv := func(key string, target *string) {
		if value, ok := os.LookupEnv(key); ok {
			*target = strings.TrimSpace(value)
		}
	}
	applyEnv("DB_USER", &ths.config.DBConfig.Username)
	applyEnv("DB_PASSWORD", &ths.config.DBConfig.Password)
	applyEnv("DB_HOST", &ths.config.DBConfig.Host)
	applyEnv("DB_NAME", &ths.config.DBConfig.DBName)
	applyEnv("DB_SSLMODE", &ths.config.DBConfig.SSL)
	if strings.EqualFold(os.Getenv("ENV_MODE"), "prod") {
		if len(os.Getenv("API_BEARER_TOKEN")) < 32 {
			return fmt.Errorf("API_BEARER_TOKEN must contain at least 32 characters in production")
		}
		if ths.config.DBConfig.Password == "" || ths.config.DBConfig.Host == "" {
			return fmt.Errorf("DB_PASSWORD and DB_HOST must be configured in production")
		}
		if ths.config.DBConfig.SSL == "" || ths.config.DBConfig.SSL == "disable" {
			return fmt.Errorf("DB_SSLMODE must enable TLS in production (for example verify-full)")
		}
	}
	ths.server = tenpoHttp.NewHTTPServer(ths.config.ServerConfig)

	db, err := tenpoSql.NewClient(ths.config.DBConfig)
	if err != nil {
		return fmt.Errorf("failed to open database connection: %s", err.Error())
	}

	ths.db = db
	repository := repository.New(db)
	service := service.New(repository)
	validator := validator.New()
	handler := handler.New(service, validator)

	ths.server.AddRoute(http.MethodGet, temochi.PATH_GET_STOCKS, "GetStocks", handler.GetStocks())
	ths.server.AddRoute(http.MethodPost, temochi.PATH_UPSERT_STOCKS, "UpsertStocks", handler.UpsertStocks())
	ths.server.AddRoute(http.MethodPut, temochi.PATH_UPDATE_CHANNELS_STOCK, "UpdateChannelStocks", handler.UpdateChannelStocks())
	ths.server.AddRoute(http.MethodPatch, temochi.PATH_DELETE_CHANNEL_STOCK, "DeleteChannelStock", handler.DeleteChannelStock())
	ths.server.AddRoute(http.MethodDelete, temochi.PATH_DELETE_STOCK, "DeleteStock", handler.DeleteStock())

	return nil
}

func (ths component) Start() error {
	if err := ths.server.Start(); err != nil {
		return fmt.Errorf("failed to start http server: %s", err.Error())
	}

	return nil
}

func (ths component) Stop() error {
	if ths.server != nil {
		if err := ths.server.Stop(); err != nil {
			return fmt.Errorf("failed to stop HTTP server: %w", err)
		}
	}
	if ths.db != nil {
		if err := ths.db.Close(); err != nil {
			return fmt.Errorf("failed to close database: %w", err)
		}
	}
	return nil
}
