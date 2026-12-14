package main

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/auth"
	"agentrally/orchestrator/internal/clusters"
	"agentrally/orchestrator/internal/connector"
	"agentrally/orchestrator/internal/e2b"
	"agentrally/orchestrator/internal/httpapi"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/store"
	"agentrally/orchestrator/internal/toolgateway"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	if e := run(); e != nil {
		log.Fatal(e)
	}
}
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) > 1 && os.Args[1] == "gateway-sync" {
		if len(os.Args) > 3 || len(os.Args) == 3 && os.Args[2] != "--once" {
			return errors.New("usage: orchestrator gateway-sync [--once]")
		}
		return toolgateway.Sync(ctx, toolgateway.SyncConfigFromEnv(), len(os.Args) == 3)
	}
	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	db, e := metadata.Open(startup, metadata.ConfigFromEnv())
	if e != nil {
		return e
	}
	defer db.Close()
	if len(os.Args) > 1 {
		if len(os.Args) != 3 {
			return fmt.Errorf("usage: orchestrator metadata-export|metadata-import FILE; orchestrator admin-reset USERNAME (password on stdin)")
		}
		switch os.Args[1] {
		case "admin-reset":
			password, err := io.ReadAll(io.LimitReader(os.Stdin, 75))
			if err != nil {
				return err
			}
			_, err = (&auth.Service{Repository: db}).RecoverAdmin(startup, os.Args[2], strings.TrimRight(string(password), "\r\n"))
			if err != nil {
				return err
			}
			fmt.Println("Administrator recovered; all sessions revoked; change password on next login.")
			return nil
		case "metadata-export":
			snapshot, err := metadata.Export(startup, db)
			if err != nil {
				return err
			}
			return metadata.WriteSnapshot(os.Args[2], snapshot)
		case "metadata-import":
			snapshot, err := metadata.ReadSnapshot(os.Args[2])
			if err != nil {
				return err
			}
			return metadata.Import(startup, db, snapshot)
		default:
			return fmt.Errorf("unknown command")
		}
	}
	repository := &store.Store{Repository: db}
	if e = repository.Init(startup); e != nil {
		return e
	}
	accounts := &auth.Service{Repository: db, RequireBootstrapPasswordChange: os.Getenv("AGENTRALLY_BOOTSTRAP_ADMIN_REQUIRE_PASSWORD_CHANGE") != "false"}
	if e = accounts.Init(startup, api.Credentials{Username: os.Getenv("AGENTRALLY_BOOTSTRAP_ADMIN_USERNAME"), Password: os.Getenv("AGENTRALLY_BOOTSTRAP_ADMIN_PASSWORD")}); e != nil {
		return e
	}
	addr := os.Getenv("AGENTRALLY_API_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	publicURL := strings.TrimSuffix(os.Getenv("AGENTRALLY_AUTH_PUBLIC_URL"), "/")
	apiPublicURL := strings.TrimSuffix(os.Getenv("AGENTRALLY_AUTH_API_PUBLIC_URL"), "/")
	for name, origin := range map[string]string{"AGENTRALLY_AUTH_PUBLIC_URL": publicURL, "AGENTRALLY_AUTH_API_PUBLIC_URL": apiPublicURL} {
		if origin == "" {
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
			return fmt.Errorf("%s must be an absolute HTTP(S) origin without a path", name)
		}
	}
	if os.Getenv("AGENTRALLY_AUTH_OIDC_ENABLED") == "true" {
		if os.Getenv("AGENTRALLY_AUTH_COOKIE_SECURE") == "false" {
			return errors.New("OIDC requires secure cookies and an HTTPS public URL")
		}
		accounts.OIDC, e = auth.NewOIDCProvider(startup, auth.OIDCConfig{
			IssuerURL: os.Getenv("AGENTRALLY_AUTH_OIDC_ISSUER_URL"), ClientID: os.Getenv("AGENTRALLY_AUTH_OIDC_CLIENT_ID"), ClientSecret: os.Getenv("AGENTRALLY_AUTH_OIDC_CLIENT_SECRET"), DisplayName: os.Getenv("AGENTRALLY_AUTH_OIDC_DISPLAY_NAME"), PublicURL: publicURL, CAFile: os.Getenv("AGENTRALLY_AUTH_OIDC_CA_FILE"), Scopes: strings.Fields(os.Getenv("AGENTRALLY_AUTH_OIDC_SCOPES")),
		})
		if e != nil {
			return e
		}
	}
	gatewayConfig, e := toolgateway.ConfigFromEnv()
	if e != nil {
		return e
	}
	connectorBroker := connector.New(db)
	clusterClients, e := clusters.Load(os.Getenv("AGENTRALLY_CLUSTERS_FILE"), connectorBroker)
	if e != nil {
		return e
	}
	enabled := os.Getenv("AGENTRALLY_E2B_ENABLED") == "true"
	var profiles map[string]e2b.Profile
	if profileFile := os.Getenv("AGENTRALLY_E2B_PROFILES_FILE"); profileFile != "" {
		profiles, e = e2b.LoadProfiles(profileFile)
		if e != nil {
			return e
		}
	}
	sdkOrigin := strings.TrimSuffix(os.Getenv("AGENTRALLY_E2B_PUBLIC_URL"), "/")
	if sdkOrigin != "" && (e2b.Authority(sdkOrigin) == e2b.Authority(publicURL) || e2b.Authority(sdkOrigin) == e2b.Authority(apiPublicURL)) {
		return fmt.Errorf("E2B authority must differ from native/UI public authority")
	}
	compatibility, e := e2b.New(db, clusterClients, profiles, sdkOrigin, enabled)
	if e != nil {
		return e
	}
	compatibility.Audit = slog.New(slog.NewJSONHandler(os.Stdout, nil))
	// SDK execution has no production transport. Do not run its historical
	// cleanup loop against the restricted management Connector.
	var vault *toolgateway.Vault
	if gatewayConfig.Enabled {
		vault, e = toolgateway.NewVault(db, os.Getenv("AGENTRALLY_CREDENTIAL_KEY"))
		if e != nil {
			return e
		}
		if vault == nil {
			return errors.New("tool gateway requires AGENTRALLY_CREDENTIAL_KEY")
		}
	}
	gateway, e := toolgateway.New(db, clusterClients, gatewayConfig, vault)
	if e != nil {
		return e
	}
	handler := (&httpapi.Server{Store: repository, Clusters: clusterClients, Connector: connectorBroker, ConnectorOperatorChartVersion: os.Getenv("AGENTRALLY_CONNECTOR_OPERATOR_CHART_VERSION"), Auth: accounts, E2B: compatibility, ToolGateway: gateway, CookieSecure: os.Getenv("AGENTRALLY_AUTH_COOKIE_SECURE") != "false", PublicURL: publicURL, APIPublicURL: apiPublicURL, RegistrationDisabled: os.Getenv("AGENTRALLY_AUTH_REGISTRATION_ENABLED") != "true"}).Handler()
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	servers := []*http.Server{server}
	if gatewayConfig.Enabled {
		controlAddr := os.Getenv("AGENTRALLY_TOOL_GATEWAY_CONTROL_ADDR")
		if controlAddr == "" {
			controlAddr = ":8082"
		}
		if controlAddr == addr {
			return errors.New("tool gateway control listener must be separate from public API")
		}
		servers = append(servers, &http.Server{Addr: controlAddr, Handler: gateway.InternalHandler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 12 * time.Second, WriteTimeout: 15 * time.Second})
	}
	tlsAddress, certificateFile, keyFile := os.Getenv("AGENTRALLY_PUBLIC_TLS_ADDR"), os.Getenv("AGENTRALLY_PUBLIC_TLS_CERT_FILE"), os.Getenv("AGENTRALLY_PUBLIC_TLS_KEY_FILE")
	if tlsAddress != "" || certificateFile != "" || keyFile != "" {
		if tlsAddress == "" || certificateFile == "" || keyFile == "" || tlsAddress == addr {
			return fmt.Errorf("public TLS requires a separate address and certificate/key files")
		}
		certificate, err := tls.LoadX509KeyPair(certificateFile, keyFile)
		if err != nil {
			return fmt.Errorf("public TLS certificate/key unavailable or invalid")
		}
		servers = append(servers, &http.Server{Addr: tlsAddress, Handler: handler, ReadHeaderTimeout: 10 * time.Second, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}})
	}
	go func() {
		authTick := time.NewTicker(time.Minute)
		defer authTick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-authTick.C:
				if e := accounts.Collect(ctx); e != nil {
					log.Printf("session cleanup failed: %v", e)
				}

			}
		}
	}()
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, listener := range servers {
			if listener.Shutdown(shutdown) != nil {
				_ = listener.Close()
			}
		}
	}()
	listenErrors := make(chan error, len(servers))
	for _, listener := range servers {
		go func() {
			if listener.TLSConfig != nil {
				listenErrors <- listener.ListenAndServeTLS("", "")
			} else {
				listenErrors <- listener.ListenAndServe()
			}
		}()
	}
	e = <-listenErrors
	stop()
	<-shutdownDone
	if e == http.ErrServerClosed {
		return nil
	}
	return e
}
