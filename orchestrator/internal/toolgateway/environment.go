package toolgateway

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
)

func ConfigFromEnv() (Config, error) {
	c := Config{Enabled: os.Getenv("AGENTRALLY_TOOL_GATEWAY_ENABLED") == "true", PublicURL: os.Getenv("AGENTRALLY_TOOL_GATEWAY_PUBLIC_URL"), ControlURL: os.Getenv("AGENTRALLY_TOOL_GATEWAY_CONTROL_URL"), DataURL: os.Getenv("AGENTRALLY_TOOL_GATEWAY_DATA_URL"), AdminURL: os.Getenv("AGENTRALLY_TOOL_GATEWAY_ADMIN_URL"), ControlToken: os.Getenv("AGENTRALLY_TOOL_GATEWAY_CONTROL_TOKEN")}
	if !c.Enabled {
		return c, nil
	}
	if value := os.Getenv("AGENTRALLY_TOOL_GATEWAY_ALLOWED_ORIGINS"); value != "" {
		if json.Unmarshal([]byte(value), &c.AllowedOrigins) != nil {
			return c, errors.New("invalid tool gateway allowed origins JSON")
		}
	}
	if value := os.Getenv("AGENTRALLY_TOOL_GATEWAY_PORT"); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil {
			return c, errors.New("invalid tool gateway port")
		}
		c.Port = port
	}
	return c, nil
}
func SyncConfigFromEnv() SyncConfig {
	listen := os.Getenv("AGENTRALLY_TOOL_GATEWAY_SYNC_ADDR")
	if listen == "" {
		listen = ":8081"
	}
	stats := os.Getenv("AGENTRALLY_TOOL_GATEWAY_STATS_URL")
	if stats == "" {
		stats = "http://127.0.0.1:15020/metrics"
	}
	return SyncConfig{ControlURL: os.Getenv("AGENTRALLY_TOOL_GATEWAY_CONTROL_URL"), ControlToken: os.Getenv("AGENTRALLY_TOOL_GATEWAY_CONTROL_TOKEN"), Path: os.Getenv("AGENTRALLY_TOOL_GATEWAY_CONFIG_PATH"), Listen: listen, StatsURL: stats}
}
