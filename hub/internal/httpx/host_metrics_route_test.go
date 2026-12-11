package httpx

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"arkade/hub/internal/auth"
	agents "arkade/hub/internal/controller/agents"
	"github.com/gogf/gf/v2/net/ghttp"
)

func TestHostMetricsHistoryRoutesBindAndRequireSession(t *testing.T) {
	s := ghttp.GetServer(uniqueServerName())
	s.SetDumpRouterMap(false)
	bindNativeModule(s, Deps{Auth: auth.NewService(nil, 0), Log: slog.Default()}, agents.New(agents.Deps{Session: newSessionAccessor()}))
	base := startRouterForTest(t, s)

	for _, path := range []string{
		"/api/host-metrics/history",
		"/api/agents/agent-local/host-metrics/history",
	} {
		resp, body := doHTTP(t, http.MethodGet, base+path, "", nil)
		if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(body), `"unauthorized"`) {
			t.Fatalf("路由 %s 应绑定并要求登录，实际：%d %s", path, resp.StatusCode, body)
		}
	}
}
