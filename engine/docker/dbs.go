package docker

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var validDBArgRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)

// validateDBArg rejects empty/leading-hyphen/unsafe database CLI parameters to prevent flag injection.
func validateDBArg(name, val string) error {
	if val == "" {
		return nil
	}
	if strings.HasPrefix(val, "-") || !validDBArgRe.MatchString(val) {
		return fmt.Errorf("invalid %s %q", name, val)
	}
	return nil
}

// DBEngine describes a managed database engine specification.
type DBEngine struct {
	Name              string   `json:"name"`
	Image             string   `json:"image"`
	DefaultVer        string   `json:"default_version"`
	SupportedVersions []string `json:"supported_versions"`
	DefaultPort       int      `json:"default_port"`
	NativePort        int      `json:"native_port,omitempty"`
	HTTPPort          int      `json:"http_port,omitempty"`
	DefaultUser       string   `json:"default_user,omitempty"`
	DefaultDB         string   `json:"default_db,omitempty"`
	URIScheme         string   `json:"uri_scheme,omitempty"`
	VolumePath        string   `json:"volume_path"`
	Healthcheck       []string `json:"healthcheck"`
	TLSEnv            bool     `json:"tls_env"`
	CLIBin            string   `json:"cli_bin"`
	DumpBin           string   `json:"dump_bin,omitempty"`
}

var dbEngines = map[string]DBEngine{
	"postgres": {
		Name: "postgres", Image: "postgres", DefaultVer: "19",
		SupportedVersions: []string{"19", "18", "17", "16", "15"},
		DefaultPort: 5432, NativePort: 5432,
		DefaultUser: "postgres", DefaultDB: "postgres", URIScheme: "postgresql",
		VolumePath: "/var/lib/postgresql", Healthcheck: []string{"CMD-SHELL", `pg_isready -U "${POSTGRES_USER:-postgres}" -d "${POSTGRES_DB:-postgres}"`},
		TLSEnv: true, CLIBin: "psql", DumpBin: "pg_dump",
	},
	"pgvector": {
		Name: "pgvector", Image: "pgvector/pgvector", DefaultVer: "pg19",
		SupportedVersions: []string{"pg19", "pg18", "pg17", "pg16", "pg15"},
		DefaultPort: 5432, NativePort: 5432,
		DefaultUser: "postgres", DefaultDB: "postgres", URIScheme: "postgresql",
		VolumePath: "/var/lib/postgresql", Healthcheck: []string{"CMD-SHELL", `pg_isready -U "${POSTGRES_USER:-postgres}" -d "${POSTGRES_DB:-postgres}"`},
		TLSEnv: true, CLIBin: "psql", DumpBin: "pg_dump",
	},
	"mysql": {
		Name: "mysql", Image: "mysql", DefaultVer: "9.7",
		SupportedVersions: []string{"9.7", "8.4"},
		DefaultPort: 3306, NativePort: 3306,
		DefaultUser: "root", URIScheme: "mysql",
		VolumePath: "/var/lib/mysql", Healthcheck: []string{"CMD-SHELL", "mysqladmin ping -h 127.0.0.1 --silent"},
		TLSEnv: true, CLIBin: "mysql", DumpBin: "mysqldump",
	},
	"mariadb": {
		Name: "mariadb", Image: "mariadb", DefaultVer: "12.3",
		SupportedVersions: []string{"12.3", "11.8", "11.4", "10.11"},
		DefaultPort: 3306, NativePort: 3306,
		DefaultUser: "root", URIScheme: "mysql",
		VolumePath: "/var/lib/mysql", Healthcheck: []string{"CMD", "healthcheck.sh", "--connect", "--innodb_initialized"},
		TLSEnv: true, CLIBin: "mariadb", DumpBin: "mariadb-dump",
	},
	"redis": {
		Name: "redis", Image: "redis", DefaultVer: "8",
		SupportedVersions: []string{"8.12", "8", "7.4"},
		DefaultPort: 6379, NativePort: 6379, URIScheme: "redis",
		VolumePath: "/data", Healthcheck: []string{"CMD", "redis-cli", "ping"},
		TLSEnv: true, CLIBin: "redis-cli", DumpBin: "redis-cli",
	},
	"valkey": {
		Name: "valkey", Image: "valkey/valkey", DefaultVer: "9.2",
		SupportedVersions: []string{"9.2", "9.1", "9.0", "8.1"},
		DefaultPort: 6379, NativePort: 6379, URIScheme: "redis",
		VolumePath: "/data", Healthcheck: []string{"CMD", "valkey-cli", "ping"},
		TLSEnv: true, CLIBin: "valkey-cli", DumpBin: "valkey-cli",
	},
	"mongo": {
		Name: "mongo", Image: "mongo", DefaultVer: "9.0",
		SupportedVersions: []string{"9.0", "8.3", "8.0", "7.0"},
		DefaultPort: 27017, NativePort: 27017, URIScheme: "mongodb",
		VolumePath: "/data/db", Healthcheck: []string{"CMD", "mongosh", "--eval", "db.adminCommand('ping')"},
		TLSEnv: true, CLIBin: "mongosh", DumpBin: "mongodump",
	},
	"clickhouse": {
		Name: "clickhouse", Image: "clickhouse/clickhouse-server", DefaultVer: "26",
		SupportedVersions: []string{"26", "25"},
		DefaultPort: 8123, NativePort: 9000, HTTPPort: 8123,
		DefaultUser: "default", DefaultDB: "default", URIScheme: "clickhouse",
		VolumePath: "/var/lib/clickhouse", Healthcheck: []string{"CMD-SHELL", "wget --spider -q http://127.0.0.1:8123/ping || curl -fsS http://127.0.0.1:8123/ping >/dev/null"},
		TLSEnv: true, CLIBin: "clickhouse-client", DumpBin: "clickhouse-client",
	},
}

var pgMajorRe = regexp.MustCompile(`^(?:pg)?(\d+)`)

// DBMajorVersion extracts the leading major version integer from a database tag (0 if unknown).
func DBMajorVersion(engine, version string) int {
	v := strings.ToLower(strings.TrimSpace(version))
	if v == "" {
		if def, ok := LookupDB(engine); ok {
			v = strings.ToLower(def.DefaultVer)
		}
	}
	m := pgMajorRe.FindStringSubmatch(v)
	if len(m) < 2 {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}
	return n
}

// DBVolumePath returns the required container data mount path for an engine and version.
// PostgreSQL and pgvector >= 18 mount /var/lib/postgresql; <= 17 mount /var/lib/postgresql/data.
func DBVolumePath(engine, version string) string {
	eng := strings.ToLower(strings.TrimSpace(engine))
	if eng == "postgres" || eng == "pgvector" {
		maj := DBMajorVersion(eng, version)
		if maj > 0 && maj <= 17 {
			return "/var/lib/postgresql/data"
		}
		return "/var/lib/postgresql"
	}
	if def, ok := LookupDB(eng); ok {
		return def.VolumePath
	}
	return ""
}

// ValidateDBVersion returns a safe, validated database image tag (defaulting to the engine default).
func ValidateDBVersion(engine, version string) (string, error) {
	def, ok := LookupDB(engine)
	if !ok {
		return "", fmt.Errorf("unsupported database engine %q", engine)
	}
	v := strings.TrimSpace(version)
	if v == "" {
		return def.DefaultVer, nil
	}
	if !validDBArgRe.MatchString(v) || strings.HasPrefix(v, "-") {
		return "", fmt.Errorf("invalid database version tag %q", v)
	}
	return v, nil
}

// DBHealthcheck returns the engine healthcheck command bound to the provisioned role/database.
// For PostgreSQL and pgvector, pg_isready always passes -U and -d so Docker never probes as "root".
func DBHealthcheck(engine, user, dbName string) []string {
	eng := strings.ToLower(strings.TrimSpace(engine))
	if eng == "postgres" || eng == "pgvector" {
		u, db := NormalizeDBCreds(eng, user, dbName)
		if validateDBArg("username", u) == nil && validateDBArg("database", db) == nil {
			return []string{"CMD-SHELL", fmt.Sprintf("pg_isready -U %s -d %s", u, db)}
		}
		return []string{"CMD-SHELL", `pg_isready -U "${POSTGRES_USER:-postgres}" -d "${POSTGRES_DB:-postgres}"`}
	}
	if def, ok := LookupDB(eng); ok {
		return def.Healthcheck
	}
	return nil
}

// EnsurePostgresRoleCmd returns an idempotent command and env slice that waits for PostgreSQL
// readiness (never probing as "root") and ensures the provisioned role and database exist using
// psql identifier/literal formatting (\gexec) with zero shell or SQL password interpolation.
func EnsurePostgresRoleCmd(user, dbName, password string) (cmd []string, env []string, err error) {
	u, db := NormalizeDBCreds("postgres", user, dbName)
	if err := validateDBArg("username", u); err != nil {
		return nil, nil, err
	}
	if err := validateDBArg("database", db); err != nil {
		return nil, nil, err
	}
	script := `set -e
BOOT_USER="${POSTGRES_USER:-postgres}"
if [ "$BOOT_USER" = "root" ] || [ -z "$BOOT_USER" ]; then BOOT_USER="postgres"; fi
i=0
until pg_isready -U "$BOOT_USER" -d postgres >/dev/null 2>&1; do
  i=$((i + 1))
  if [ "$i" -ge 30 ]; then echo "postgres not ready after 30s" >&2; exit 1; fi
  sleep 1
done
export PGPASSWORD="${POSTGRES_PASSWORD:-$PG_ENSURE_PASS}"
if [ -n "$PG_ENSURE_PASS" ]; then
  psql -U "$BOOT_USER" -d postgres -v ON_ERROR_STOP=1 -v u="$PG_ENSURE_USER" -v p="$PG_ENSURE_PASS" -v d="$PG_ENSURE_DB" <<'SQL'
SELECT format('CREATE ROLE %I LOGIN SUPERUSER PASSWORD %L', :'u', :'p')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'u') \gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'d', :'u')
WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname = :'d') \gexec
SELECT format('GRANT ALL PRIVILEGES ON DATABASE %I TO %I', :'d', :'u') \gexec
SQL
else
  psql -U "$BOOT_USER" -d postgres -v ON_ERROR_STOP=1 -v u="$PG_ENSURE_USER" -v d="$PG_ENSURE_DB" <<'SQL'
SELECT format('CREATE ROLE %I LOGIN SUPERUSER', :'u')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'u') \gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'d', :'u')
WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname = :'d') \gexec
SELECT format('GRANT ALL PRIVILEGES ON DATABASE %I TO %I', :'d', :'u') \gexec
SQL
fi`
	env = []string{"PG_ENSURE_USER=" + u, "PG_ENSURE_DB=" + db}
	if password != "" {
		env = append(env, "PG_ENSURE_PASS="+password)
	}
	return []string{"/bin/sh", "-c", script}, env, nil
}

// NormalizeDBCreds ensures deterministic, valid credentials for every supported database engine.
// PostgreSQL and pgvector never default or fall back to "root" (they use "postgres").
func NormalizeDBCreds(engine, user, dbName string) (resolvedUser, resolvedDB string) {
	eng := strings.ToLower(strings.TrimSpace(engine))
	u := strings.TrimSpace(user)
	db := strings.TrimSpace(dbName)
	switch eng {
	case "postgres", "pgvector":
		if u == "" || strings.EqualFold(u, "root") {
			u = "postgres"
		}
		if db == "" {
			db = u
		}
		return u, db
	case "mysql", "mariadb":
		if u == "" {
			u = "root"
		}
		return u, db
	case "mongo":
		if u == "" {
			u = "admin"
		}
		return u, db
	case "clickhouse":
		if u == "" {
			u = "default"
		}
		if db == "" {
			db = "default"
		}
		return u, db
	case "redis", "valkey":
		return "", ""
	default:
		return u, db
	}
}

// FormatDBAuthError enriches raw database CLI authentication/role errors with the
// attempted role and database (never secrets) and an actionable remediation hint.
func FormatDBAuthError(engine, user, dbName, rawErr string) string {
	msg := strings.TrimSpace(rawErr)
	low := strings.ToLower(msg)
	isAuthErr := strings.Contains(low, "does not exist") && strings.Contains(low, "role") ||
		strings.Contains(low, "password authentication failed") ||
		strings.Contains(low, "access denied for user") ||
		strings.Contains(low, "authentication failed") ||
		strings.Contains(low, "noauth") ||
		strings.Contains(low, "wrongpass")
	if !isAuthErr {
		return msg
	}
	eng := strings.ToLower(strings.TrimSpace(engine))
	if eng == "redis" || eng == "valkey" {
		return fmt.Sprintf("Authentication mismatch (%s): %s. Verify stored password matches the running container or recreate the database.", eng, msg)
	}
	return fmt.Sprintf("Authentication mismatch (%s user=%q database=%q): %s. Verify stored credentials match the initialized container role or recreate the container on a fresh volume.", eng, user, dbName, msg)
}

// DBInitEnv returns container initialization environment variables for all supported DB engines.
func DBInitEnv(engine, user, dbName, password string) []string {
	user, dbName = NormalizeDBCreds(engine, user, dbName)
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "postgres", "pgvector":
		var out []string
		if user != "" {
			out = append(out, "POSTGRES_USER="+user)
		}
		if dbName != "" {
			out = append(out, "POSTGRES_DB="+dbName)
		}
		if password != "" {
			out = append(out, "POSTGRES_PASSWORD="+password)
		}
		out = append(out,
			"POSTGRES_HOST_AUTH_METHOD=scram-sha-256",
			"POSTGRES_INITDB_ARGS=--auth-local=scram-sha-256 --auth-host=scram-sha-256",
		)
		return out
	case "mysql":
		var out []string
		if password != "" {
			out = append(out, "MYSQL_ROOT_PASSWORD="+password)
		}
		if dbName != "" {
			out = append(out, "MYSQL_DATABASE="+dbName)
		}
		if user != "" && user != "root" {
			out = append(out, "MYSQL_USER="+user)
			if password != "" {
				out = append(out, "MYSQL_PASSWORD="+password)
			}
		}
		return out
	case "mariadb":
		var out []string
		if password != "" {
			out = append(out, "MARIADB_ROOT_PASSWORD="+password)
		}
		if dbName != "" {
			out = append(out, "MARIADB_DATABASE="+dbName)
		}
		if user != "" && user != "root" {
			out = append(out, "MARIADB_USER="+user)
			if password != "" {
				out = append(out, "MARIADB_PASSWORD="+password)
			}
		}
		return out
	case "mongo":
		var out []string
		if user != "" {
			out = append(out, "MONGO_INITDB_ROOT_USERNAME="+user)
		}
		if password != "" {
			out = append(out, "MONGO_INITDB_ROOT_PASSWORD="+password)
		}
		if dbName != "" {
			out = append(out, "MONGO_INITDB_DATABASE="+dbName)
		}
		return out
	case "clickhouse":
		var out []string
		if user != "" {
			out = append(out, "CLICKHOUSE_USER="+user)
		}
		if password != "" {
			out = append(out, "CLICKHOUSE_PASSWORD="+password)
		}
		if dbName != "" {
			out = append(out, "CLICKHOUSE_DB="+dbName)
		}
		return out
	case "redis", "valkey":
		if password != "" {
			return []string{"REDIS_PASSWORD=" + password, "REDISCLI_AUTH=" + password}
		}
		return nil
	default:
		return nil
	}
}

// ExtractDBCredsFromEnv parses container environment entries (KEY=VALUE) to recover
// database username, password, and database name for containers created before credential persistence.
func ExtractDBCredsFromEnv(engine string, env []string) (user, password, dbName string) {
	kv := make(map[string]string, len(env))
	for _, entry := range env {
		idx := strings.IndexByte(entry, '=')
		if idx <= 0 {
			continue
		}
		kv[entry[:idx]] = entry[idx+1:]
	}
	first := func(keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(kv[k]); v != "" {
				return v
			}
		}
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "postgres", "pgvector":
		u := first("POSTGRES_USER")
		db := first("POSTGRES_DB")
		if u == "" {
			u = "postgres"
		}
		if db == "" {
			db = u
		}
		return u, first("POSTGRES_PASSWORD"), db
	case "mysql":
		u := first("MYSQL_USER")
		pw := first("MYSQL_PASSWORD", "MYSQL_ROOT_PASSWORD")
		if u == "" && first("MYSQL_ROOT_PASSWORD") != "" {
			u = "root"
		}
		return u, pw, first("MYSQL_DATABASE")
	case "mariadb":
		u := first("MARIADB_USER", "MYSQL_USER")
		pw := first("MARIADB_PASSWORD", "MYSQL_PASSWORD", "MARIADB_ROOT_PASSWORD", "MYSQL_ROOT_PASSWORD")
		if u == "" && first("MARIADB_ROOT_PASSWORD", "MYSQL_ROOT_PASSWORD") != "" {
			u = "root"
		}
		return u, pw, first("MARIADB_DATABASE", "MYSQL_DATABASE")
	case "redis", "valkey":
		return "", first("REDIS_PASSWORD", "REDISCLI_AUTH", "VALKEY_PASSWORD"), ""
	case "mongo":
		return first("MONGO_INITDB_ROOT_USERNAME"), first("MONGO_INITDB_ROOT_PASSWORD"), first("MONGO_INITDB_DATABASE")
	case "clickhouse":
		return first("CLICKHOUSE_USER"), first("CLICKHOUSE_PASSWORD"), first("CLICKHOUSE_DB")
	default:
		return "", "", ""
	}
}

// DBConnURL builds an internal database connection string using the service's permanent
// internal DNS code (never a raw IP address) with properly encoded credentials.
func DBConnURL(engine, user, password, internalCode string, port int, dbName string) string {
	return DBConnURLTLS(engine, user, password, internalCode, port, dbName, false)
}

// DBExternalPort returns the standard default external port routed by the built-in L4 router.
func DBExternalPort(engine string) int {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "postgres", "pgvector":
		return 5432
	case "mysql", "mariadb":
		return 3306
	case "redis", "valkey":
		return 6379
	case "mongo":
		return 27017
	case "clickhouse":
		return 9440
	default:
		return 0
	}
}

// DBConnURLTLS builds a native database connection string with URL-encoded credentials.
// TLS query params / schemes are appended only when tlsEnabled is true (never forced on internal URIs).
func DBConnURLTLS(engine, user, password, internalCode string, port int, dbName string, tlsEnabled bool) string {
	host := strings.TrimSpace(internalCode)
	encPath := url.PathEscape(dbName)
	userinfo := func(u, p string) string {
		if u == "" && p == "" {
			return ""
		}
		if p == "" {
			return url.User(u).String() + "@"
		}
		return url.UserPassword(u, p).String() + "@"
	}
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "postgres", "pgvector":
		if port <= 0 {
			port = 5432
		}
		q := ""
		if tlsEnabled {
			q = "?sslmode=require"
		}
		return fmt.Sprintf("postgresql://%s%s:%d/%s%s", userinfo(user, password), host, port, encPath, q)
	case "mysql", "mariadb":
		if port <= 0 {
			port = 3306
		}
		q := ""
		if tlsEnabled {
			q = "?tls=true"
		}
		return fmt.Sprintf("mysql://%s%s:%d/%s%s", userinfo(user, password), host, port, encPath, q)
	case "redis", "valkey":
		if port <= 0 {
			port = 6379
		}
		scheme := "redis"
		if tlsEnabled {
			scheme = "rediss"
		}
		if password != "" {
			return fmt.Sprintf("%s://%s%s:%d/0", scheme, url.UserPassword("", password).String()+"@", host, port)
		}
		return fmt.Sprintf("%s://%s:%d/0", scheme, host, port)
	case "mongo":
		if port <= 0 {
			port = 27017
		}
		q := "authSource=admin"
		if tlsEnabled {
			q += "&tls=true"
		}
		return fmt.Sprintf("mongodb://%s%s:%d/%s?%s", userinfo(user, password), host, port, encPath, q)
	case "clickhouse":
		if port <= 0 {
			port = 9000
		}
		q := ""
		if tlsEnabled {
			q = "?secure=true"
		}
		return fmt.Sprintf("clickhouse://%s%s:%d/%s%s", userinfo(user, password), host, port, encPath, q)
	default:
		return fmt.Sprintf("%s:%d", host, port)
	}
}

// DBHTTPURL builds the HTTP endpoint URL for ClickHouse (port 8123).
func DBHTTPURL(user, password, host string, port int, dbName string, tlsEnabled bool) string {
	h := strings.TrimSpace(host)
	if h == "" {
		return ""
	}
	if port <= 0 {
		port = 8123
	}
	scheme := "http"
	if tlsEnabled {
		scheme = "https"
	}
	ui := ""
	if user != "" || password != "" {
		if password == "" {
			ui = url.User(user).String() + "@"
		} else {
			ui = url.UserPassword(user, password).String() + "@"
		}
	}
	if port > 0 && !(tlsEnabled && port == 443) && !(!tlsEnabled && port == 80) {
		return fmt.Sprintf("%s://%s%s:%d/%s", scheme, ui, h, port, url.PathEscape(dbName))
	}
	return fmt.Sprintf("%s://%s%s/%s", scheme, ui, h, url.PathEscape(dbName))
}

// DBConnectionStrings holds deterministic internal and external (domain + IP) URIs.
type DBConnectionStrings struct {
	InternalURL       string
	InternalHTTPURL   string
	ExternalHost      string
	ExternalDomain    string
	ExternalDomainURL string
	ExternalIP        string
	ExternalIPURL     string
	ExternalURL       string
	ExternalHTTPURL   string
}

// BuildDBConnections computes internal (private org network, never forcing TLS) and
// external (domain-only on standard default ports — zero raw IP URLs, zero :20000 port pool)
// URIs for all 8 engines.
func BuildDBConnections(engine, user, password, internalHost string, internalPort int, dbName string, tlsEnabled, exposeExternal bool, _ int, customDomain, _ string) DBConnectionStrings {
	eng := strings.ToLower(strings.TrimSpace(engine))
	// Internal private Docker network URIs never force TLS query parameters or schemes.
	intURL := DBConnURLTLS(eng, user, password, internalHost, internalPort, dbName, false)
	if eng == "clickhouse" {
		intURL = DBConnURLTLS(eng, user, password, internalHost, 9000, dbName, false)
	}
	extDomain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(customDomain)), ".")
	if net.ParseIP(extDomain) != nil {
		extDomain = ""
	}
	out := DBConnectionStrings{
		InternalURL:    intURL,
		ExternalHost:   extDomain,
		ExternalDomain: extDomain,
	}
	if eng == "clickhouse" {
		out.InternalHTTPURL = DBHTTPURL(user, password, internalHost, 8123, dbName, false)
	}
	if exposeExternal && extDomain != "" {
		defPort := DBExternalPort(eng)
		switch eng {
		case "postgres", "pgvector":
			// L4 router accepts both TLS SNI (SSLRequest / PG17 direct TLS) and plaintext StartupMessage.
			out.ExternalDomainURL = DBConnURLTLS(eng, user, password, extDomain, defPort, dbName, tlsEnabled)
		case "mysql", "mariadb":
			out.ExternalDomainURL = DBConnURLTLS(eng, user, password, extDomain, defPort, dbName, false)
		case "redis", "valkey", "mongo", "clickhouse":
			out.ExternalDomainURL = DBConnURLTLS(eng, user, password, extDomain, defPort, dbName, true)
			if eng == "clickhouse" {
				out.ExternalHTTPURL = DBHTTPURL(user, password, extDomain, 443, dbName, true)
			}
		}
		out.ExternalURL = out.ExternalDomainURL
	}
	return out
}

// LookupDB returns the verified engine spec for any supported database engine.
func LookupDB(engine string) (DBEngine, bool) {
	spec, ok := dbEngines[strings.ToLower(strings.TrimSpace(engine))]
	return spec, ok
}

// ListDBEngines returns all supported database engines.
func ListDBEngines() []DBEngine {
	order := []string{"postgres", "pgvector", "mysql", "mariadb", "redis", "valkey", "mongo", "clickhouse"}
	out := make([]DBEngine, 0, len(order))
	for _, k := range order {
		out = append(out, dbEngines[k])
	}
	return out
}

// DBConsoleCmd returns the CLI command and process environment variables needed to launch
// an interactive native database console without placing passwords on command lines.
func DBConsoleCmd(engine, user, dbName, password string) (cmd []string, env []string, err error) {
	user, dbName = NormalizeDBCreds(engine, user, dbName)
	if err := validateDBArg("username", user); err != nil {
		return nil, nil, err
	}
	if err := validateDBArg("database", dbName); err != nil {
		return nil, nil, err
	}
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "postgres", "pgvector":
		user, dbName = NormalizeDBCreds(engine, user, dbName)
		cmd = []string{"psql", "-U", user, "-d", dbName}
		if password != "" {
			env = append(env, "PGPASSWORD="+password)
		}
		return cmd, env, nil
	case "mysql":
		if user == "" {
			user = "root"
		}
		cmd = []string{"mysql", "-u", user}
		if dbName != "" {
			cmd = append(cmd, dbName)
		}
		if password != "" {
			env = append(env, "MYSQL_PWD="+password)
		}
		return cmd, env, nil
	case "mariadb":
		if user == "" {
			user = "root"
		}
		cmd = []string{"mariadb", "-u", user}
		if dbName != "" {
			cmd = append(cmd, dbName)
		}
		if password != "" {
			env = append(env, "MYSQL_PWD="+password)
		}
		return cmd, env, nil
	case "redis":
		cmd = []string{"redis-cli"}
		if password != "" {
			env = append(env, "REDISCLI_AUTH="+password)
		}
		return cmd, env, nil
	case "valkey":
		cmd = []string{"valkey-cli"}
		if password != "" {
			env = append(env, "REDISCLI_AUTH="+password)
		}
		return cmd, env, nil
	case "mongo":
		cmd = []string{"mongosh"}
		if user != "" {
			cmd = append(cmd, "-u", user, "--authenticationDatabase", "admin")
		}
		if dbName != "" {
			cmd = append(cmd, dbName)
		}
		if password != "" {
			env = append(env, "MDB_PASS="+password)
			cmd = []string{"sh", "-c", `if [ -n "$2" ]; then exec mongosh -u "$1" --authenticationDatabase admin -p "$MDB_PASS" "$2"; else exec mongosh -u "$1" --authenticationDatabase admin -p "$MDB_PASS"; fi`, "_", user, dbName}
		}
		return cmd, env, nil
	case "clickhouse":
		if user == "" {
			user = "default"
		}
		cmd = []string{"clickhouse-client", "--user", user}
		if dbName != "" {
			cmd = append(cmd, "--database", dbName)
		}
		if password != "" {
			env = append(env, "CLICKHOUSE_PASSWORD="+password)
			cmd = []string{"sh", "-c", `exec clickhouse-client --user "$1" --database "$2" --password "$CLICKHOUSE_PASSWORD"`, "_", user, dbName}
		}
		return cmd, env, nil
	default:
		return nil, nil, fmt.Errorf("unsupported database engine %q", engine)
	}
}

// DBQueryCmd builds a non-interactive CLI invocation for executing a single query against a database container.
// Passwords are passed strictly via process environment variables and query text is never shell-interpolated.
func DBQueryCmd(engine, user, dbName, password, query string) (cmd []string, env []string, format string, err error) {
	user, dbName = NormalizeDBCreds(engine, user, dbName)
	if err := validateDBArg("username", user); err != nil {
		return nil, nil, "", err
	}
	if err := validateDBArg("database", dbName); err != nil {
		return nil, nil, "", err
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil, "", fmt.Errorf("query is required")
	}
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "postgres", "pgvector":
		user, dbName = NormalizeDBCreds(engine, user, dbName)
		cmd = []string{"psql", "-U", user, "-d", dbName, "--no-psqlrc", "-v", "ON_ERROR_STOP=1", "-P", "pager=off", "-A", "-F", "\t", "-c", q}
		if password != "" {
			env = append(env, "PGPASSWORD="+password)
		}
		return cmd, env, "tsv", nil
	case "mysql":
		if user == "" {
			user = "root"
		}
		cmd = []string{"mysql", "-u", user, "--batch", "--raw"}
		if dbName != "" {
			cmd = append(cmd, "-D", dbName)
		}
		cmd = append(cmd, "-e", q)
		if password != "" {
			env = append(env, "MYSQL_PWD="+password)
		}
		return cmd, env, "tsv", nil
	case "mariadb":
		if user == "" {
			user = "root"
		}
		cmd = []string{"mariadb", "-u", user, "--batch", "--raw"}
		if dbName != "" {
			cmd = append(cmd, "-D", dbName)
		}
		cmd = append(cmd, "-e", q)
		if password != "" {
			env = append(env, "MYSQL_PWD="+password)
		}
		return cmd, env, "tsv", nil
	case "clickhouse":
		if user == "" {
			user = "default"
		}
		if dbName == "" {
			dbName = "default"
		}
		if password != "" {
			env = append(env, "CLICKHOUSE_PASSWORD="+password)
			cmd = []string{"sh", "-c", `exec clickhouse-client --user "$1" --database "$2" --password "$CLICKHOUSE_PASSWORD" --format TSVWithNames --query "$3"`, "_", user, dbName, q}
		} else {
			cmd = []string{"clickhouse-client", "--user", user, "--database", dbName, "--format", "TSVWithNames", "--query", q}
		}
		return cmd, env, "tsv", nil
	case "redis":
		args := splitSimpleArgs(q)
		if len(args) == 0 {
			return nil, nil, "", fmt.Errorf("query is required")
		}
		cmd = append([]string{"redis-cli", "--no-auth-warning"}, args...)
		if password != "" {
			env = append(env, "REDISCLI_AUTH="+password)
		}
		return cmd, env, "raw", nil
	case "valkey":
		args := splitSimpleArgs(q)
		if len(args) == 0 {
			return nil, nil, "", fmt.Errorf("query is required")
		}
		cmd = append([]string{"valkey-cli", "--no-auth-warning"}, args...)
		if password != "" {
			env = append(env, "REDISCLI_AUTH="+password)
		}
		return cmd, env, "raw", nil
	case "mongo":
		if password != "" {
			env = append(env, "MDB_PASS="+password)
			cmd = []string{"sh", "-c", `if [ -n "$2" ]; then exec mongosh --quiet -u "$1" --authenticationDatabase admin -p "$MDB_PASS" "$2" --eval "$3"; else exec mongosh --quiet -u "$1" --authenticationDatabase admin -p "$MDB_PASS" --eval "$3"; fi`, "_", user, dbName, q}
		} else {
			cmd = []string{"mongosh", "--quiet"}
			if user != "" {
				cmd = append(cmd, "-u", user, "--authenticationDatabase", "admin")
			}
			if dbName != "" {
				cmd = append(cmd, dbName)
			}
			cmd = append(cmd, "--eval", q)
		}
		return cmd, env, "raw", nil
	default:
		return nil, nil, "", fmt.Errorf("unsupported database engine %q", engine)
	}
}

func splitSimpleArgs(input string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	escaped := false
	inToken := false
	for _, r := range input {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			inToken = true
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped = true
			inToken = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			inToken = true
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			inToken = true
			continue
		}
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			if inToken {
				out = append(out, cur.String())
				cur.Reset()
				inToken = false
			}
			continue
		}
		cur.WriteRune(r)
		inToken = true
	}
	if inToken {
		out = append(out, cur.String())
	}
	return out
}
