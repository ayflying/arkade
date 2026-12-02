// Package testdb provisions isolated real PostgreSQL databases for tests.
package testdb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

const templateLockID int64 = 99887766

var safeTemplateKeyRe = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)

func parseBaseDSN(t testing.TB) (base string, u *url.URL, isURL bool) {
	t.Helper()
	base = os.Getenv("ARKADE_TEST_PG_DSN")
	if base == "" {
		t.Fatal("ARKADE_TEST_PG_DSN is required for real PostgreSQL tests (role needs CREATEDB)")
	}
	parsed, err := url.Parse(base)
	isURL = err == nil && (parsed.Scheme == "postgres" || parsed.Scheme == "postgresql")
	if !isURL && !strings.Contains(base, "dbname=") {
		t.Fatal("ARKADE_TEST_PG_DSN must be a PostgreSQL URL or libpq keyword DSN with dbname")
	}
	return base, parsed, isURL
}

func dsnWithDB(base string, u *url.URL, isURL bool, dbName string) string {
	if isURL {
		cloned := *u
		cloned.Path = "/" + dbName
		cloned.RawPath = ""
		return cloned.String()
	}
	return base + " dbname=" + dbName
}

func randomDBName(t testing.TB, prefix string) string {
	t.Helper()
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	return prefix + hex.EncodeToString(random[:])
}

// createDatabaseFileCopy 优先使用 PostgreSQL 15+ 的 STRATEGY FILE_COPY，避免默认 WAL_LOG
// 在高频测试建库时写入大量 WAL 日志与检查点；遇到低版本不支持时自动回退标准语句。
func createDatabaseFileCopy(ctx context.Context, execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, name, template string) error {
	_, err := execer.ExecContext(ctx, `CREATE DATABASE "`+name+`" TEMPLATE "`+template+`" STRATEGY FILE_COPY`)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "syntax error") {
		_, err = execer.ExecContext(ctx, `CREATE DATABASE "`+name+`" TEMPLATE "`+template+`"`)
	}
	return err
}

func registerDropCleanup(t testing.TB, base, name string) {
	t.Helper()
	t.Cleanup(func() {
		admin, err := sql.Open("postgres", base)
		if err != nil {
			t.Errorf("open cleanup connection for %s: %v", name, err)
			return
		}
		defer admin.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		// FORCE also releases forgotten client connections; never touches base DB.
		if _, err := admin.ExecContext(ctx, `DROP DATABASE IF EXISTS "`+name+`" WITH (FORCE)`); err != nil {
			t.Errorf("drop isolated PostgreSQL database %s: %v", name, err)
		}
	})
}

// New creates one empty database per call from template0. The base role must have CREATEDB privilege.
// Tests must close their own pools before cleanup (register after New returns).
// A missing or unreachable server is a hard failure, never a skipped PG test.
func New(t testing.TB) string {
	t.Helper()
	base, u, isURL := parseBaseDSN(t)
	admin, err := sql.Open("postgres", base)
	if err != nil {
		t.Fatal("invalid ARKADE_TEST_PG_DSN")
	}
	defer admin.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err = admin.PingContext(ctx); err != nil {
		t.Fatal("PostgreSQL test server unavailable (check ARKADE_TEST_PG_DSN and server status)")
	}
	name := randomDBName(t, "arkade_test_")
	if err = createDatabaseFileCopy(ctx, admin, name, "template0"); err != nil {
		t.Fatalf("create isolated PostgreSQL database (CREATEDB required): %v", err)
	}
	registerDropCleanup(t, base, name)
	return dsnWithDB(base, u, isURL, name)
}

// NewFromTemplate 从按 templateKey 命名的已初始化模板库克隆一个独立测试库，
// 并在测试结束时自动删除该克隆库。
func NewFromTemplate(t testing.TB, templateKey string, initFn func(ctx context.Context, dsn string) error) string {
	t.Helper()
	return cloneFromTemplate(t, templateKey, initFn, true)
}

// NewPersistentFromTemplate 从已初始化模板库克隆一个进程级复用的测试库（由调用方通过 TRUNCATE 复用，
// 不在单条测试结束时 DROP），大幅消除高频建库/删库与 ORM 元数据预热开销。
func NewPersistentFromTemplate(t testing.TB, templateKey string, initFn func(ctx context.Context, dsn string) error) string {
	t.Helper()
	return cloneFromTemplate(t, templateKey, initFn, false)
}

func cloneFromTemplate(t testing.TB, templateKey string, initFn func(ctx context.Context, dsn string) error, dropOnCleanup bool) string {
	t.Helper()
	if !safeTemplateKeyRe.MatchString(templateKey) {
		t.Fatalf("invalid templateKey %q", templateKey)
	}
	base, u, isURL := parseBaseDSN(t)
	admin, err := sql.Open("postgres", base)
	if err != nil {
		t.Fatal("invalid ARKADE_TEST_PG_DSN")
	}
	defer admin.Close()
	admin.SetMaxOpenConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	conn, err := admin.Conn(ctx)
	if err != nil {
		t.Fatal("PostgreSQL test server unavailable (check ARKADE_TEST_PG_DSN and server status)")
	}
	defer conn.Close()

	if _, err = conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", templateLockID); err != nil {
		t.Fatalf("acquire testdb template lock: %v", err)
	}
	defer func() {
		unlockCtx, unlockCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer unlockCancel()
		_, _ = conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock($1)", templateLockID)
	}()

	tmplName := "arkade_tmpl_" + templateKey
	var exists bool
	if err = conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)", tmplName).Scan(&exists); err != nil {
		t.Fatalf("check template database: %v", err)
	}
	if !exists {
		if err = createDatabaseFileCopy(ctx, conn, tmplName, "template0"); err != nil {
			t.Fatalf("create template database %s: %v", tmplName, err)
		}
		tmplDSN := dsnWithDB(base, u, isURL, tmplName)
		if err = initFn(ctx, tmplDSN); err != nil {
			_, _ = conn.ExecContext(ctx, `DROP DATABASE IF EXISTS "`+tmplName+`" WITH (FORCE)`)
			t.Fatalf("initialize template database %s: %v", tmplName, err)
		}
		// 主动结束模板库上可能残留的后台会话，确保随后的 CREATE DATABASE TEMPLATE 不会遇到占用冲突。
		_, _ = conn.ExecContext(ctx, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()", tmplName)
		for range 20 {
			var active int
			if qerr := conn.QueryRowContext(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname = $1", tmplName).Scan(&active); qerr == nil && active == 0 {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
	}

	name := randomDBName(t, "arkade_test_")
	if err = createDatabaseFileCopy(ctx, conn, name, tmplName); err != nil {
		t.Fatalf("clone template database %s -> %s: %v", tmplName, name, err)
	}
	if dropOnCleanup {
		registerDropCleanup(t, base, name)
	}
	return dsnWithDB(base, u, isURL, name)
}
