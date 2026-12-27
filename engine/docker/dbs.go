package docker

import (
	"fmt"
	"net/url"
	"regexp"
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
	Name        string   `json:"name"`
	Image       string   `json:"image"`
	DefaultVer  string   `json:"default_version"`
	DefaultPort int      `json:"default_port"`
	VolumePath  string   `json:"volume_path"`
	Healthcheck []string `json:"healthcheck"`
	TLSEnv      bool     `json:"tls_env"`
	CLIBin      string   `json:"cli_bin"`
}

var dbEngines = map[string]DBEngine{
	"postgres": {
		Name: "postgres", Image: "postgres", DefaultVer: "17-alpine", DefaultPort: 5432,
		VolumePath: "/var/lib/postgresql/data", Healthcheck: []string{"CMD-SHELL", "pg_isready"},
		TLSEnv: true, CLIBin: "psql",
	},
	"pgvector": {
		Name: "pgvector", Image: "pgvector/pgvector", DefaultVer: "pg17", DefaultPort: 5432,
		VolumePath: "/var/lib/postgresql/data", Healthcheck: []string{"CMD-SHELL", "pg_isready"},
		TLSEnv: true, CLIBin: "psql",
	},
	"mysql": {
		Name: "mysql", Image: "mysql", DefaultVer: "8.4", DefaultPort: 3306,
		VolumePath: "/var/lib/mysql", Healthcheck: []string{"CMD", "mysqladmin", "ping", "-h", "localhost"},
		TLSEnv: true, CLIBin: "mysql",
	},
	"mariadb": {
		Name: "mariadb", Image: "mariadb", DefaultVer: "11", DefaultPort: 3306,
		VolumePath: "/var/lib/mysql", Healthcheck: []string{"CMD", "healthcheck.sh", "--connect", "--innodb_initialized"},
		TLSEnv: true, CLIBin: "mariadb",
	},
	"redis": {
		Name: "redis", Image: "redis", DefaultVer: "7-alpine", DefaultPort: 6379,
		VolumePath: "/data", Healthcheck: []string{"CMD", "redis-cli", "ping"},
		TLSEnv: true, CLIBin: "redis-cli",
	},
	"valkey": {
		Name: "valkey", Image: "valkey/valkey", DefaultVer: "8-alpine", DefaultPort: 6379,
		VolumePath: "/data", Healthcheck: []string{"CMD", "valkey-cli", "ping"},
		TLSEnv: true, CLIBin: "valkey-cli",
	},
	"mongo": {
		Name: "mongo", Image: "mongo", DefaultVer: "7", DefaultPort: 27017,
		VolumePath: "/data/db", Healthcheck: []string{"CMD", "mongosh", "--eval", "db.adminCommand('ping')"},
		TLSEnv: true, CLIBin: "mongosh",
	},
	"clickhouse": {
		Name: "clickhouse", Image: "clickhouse/clickhouse-server", DefaultVer: "24-alpine", DefaultPort: 8123,
		VolumePath: "/var/lib/clickhouse", Healthcheck: []string{"CMD", "wget", "--spider", "-q", "http://127.0.0.1:8123/ping"},
		TLSEnv: true, CLIBin: "clickhouse-client",
	},
}

// DBConnURL builds an internal database connection string using the service's permanent
// internal DNS code (never a raw IP address) with properly encoded credentials.
func DBConnURL(engine, user, password, internalCode string, port int, dbName string) string {
	return DBConnURLTLS(engine, user, password, internalCode, port, dbName, false)
}

// DBConnURLTLS builds an internal database connection string reflecting actual TLS state
// and URL-encoding userinfo and database names.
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
		sslMode := "disable"
		if tlsEnabled {
			sslMode = "require"
		}
		return fmt.Sprintf("postgres://%s%s:%d/%s?sslmode=%s", userinfo(user, password), host, port, encPath, sslMode)
	case "mysql", "mariadb":
		if port <= 0 {
			port = 3306
		}
		q := ""
		if tlsEnabled {
			q = "?tls=true"
		}
		return fmt.Sprintf("mysql://%s%s:%d/%s%s", userinfo(user, password), host, port, encPath, q)
	case "redis":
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
	case "valkey":
		if port <= 0 {
			port = 6379
		}
		scheme := "valkey"
		if tlsEnabled {
			scheme = "valkeys"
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
			port = 8123
		}
		scheme := "http"
		if tlsEnabled {
			scheme = "https"
		}
		return fmt.Sprintf("%s://%s%s:%d/%s", scheme, userinfo(user, password), host, port, encPath)
	default:
		return fmt.Sprintf("%s:%d", host, port)
	}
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
	if err := validateDBArg("username", user); err != nil {
		return nil, nil, err
	}
	if err := validateDBArg("database", dbName); err != nil {
		return nil, nil, err
	}
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "postgres", "pgvector":
		if user == "" {
			user = "postgres"
		}
		if dbName == "" {
			dbName = user
		}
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
			cmd = []string{"sh", "-c", `exec mongosh -u "$1" --authenticationDatabase admin -p "$MDB_PASS" "$2"`, "_", user, dbName}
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
