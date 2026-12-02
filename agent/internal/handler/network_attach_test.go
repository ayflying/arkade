package handler

import (
	"context"
	"encoding/json"
	"testing"

	"arkade/agent/internal/runtime"
	"arkade/protocol/envelope"
)

type fakeAttachRuntime struct {
	*fakeRuntime
	lastConnect    runtime.NetworkConnectOptions
	lastDisconnect runtime.NetworkDisconnectOptions
	connectErr     error
	disconnectErr  error
}

func (f *fakeAttachRuntime) ConnectNetwork(_ context.Context, opts runtime.NetworkConnectOptions) error {
	f.lastConnect = opts
	return f.connectErr
}

func (f *fakeAttachRuntime) DisconnectNetwork(_ context.Context, opts runtime.NetworkDisconnectOptions) error {
	f.lastDisconnect = opts
	return f.disconnectErr
}

func TestNetworkAttachHandlers(t *testing.T) {
	rt := &fakeAttachRuntime{fakeRuntime: &fakeRuntime{}}
	reg := NewRegistry()
	RegisterDefaults(reg, rt, nil, nil)

	// Connect
	req, err := envelope.NewRequest("1", envelope.MethodNetworkConnect, "ag-1", envelope.NetworkConnectPayload{
		NetworkID:   "net-a",
		ContainerID: "ctr-a",
		Aliases:     []string{"db"},
		IPv4Address: "10.0.0.5",
	})
	if err != nil {
		t.Fatal(err)
	}
	resp := reg.Dispatch(context.Background(), req)
	if resp.Error != nil {
		t.Fatalf("connect error: %+v", resp.Error)
	}
	var res envelope.NetworkAttachResult
	if err := json.Unmarshal(resp.Payload, &res); err != nil {
		t.Fatal(err)
	}
	if !res.Connected || res.NetworkID != "net-a" || res.ContainerID != "ctr-a" {
		t.Fatalf("unexpected connect result: %+v", res)
	}
	if rt.lastConnect.IPv4Address != "10.0.0.5" {
		t.Fatalf("expected IPv4Address forwarded, got %+v", rt.lastConnect)
	}

	// Disconnect
	dreq, err := envelope.NewRequest("2", envelope.MethodNetworkDisconnect, "ag-1", envelope.NetworkDisconnectPayload{
		NetworkID:   "net-a",
		ContainerID: "ctr-a",
		Force:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	dresp := reg.Dispatch(context.Background(), dreq)
	if dresp.Error != nil {
		t.Fatalf("disconnect error: %+v", dresp.Error)
	}
	var dres envelope.NetworkAttachResult
	if err := json.Unmarshal(dresp.Payload, &dres); err != nil {
		t.Fatal(err)
	}
	if dres.Connected || !rt.lastDisconnect.Force {
		t.Fatalf("unexpected disconnect result: %+v / %+v", dres, rt.lastDisconnect)
	}

	// Unsupported runtime returns CodeUnsupported
	plainReg := NewRegistry()
	RegisterDefaults(plainReg, &fakeRuntime{}, nil, nil)
	uresp := plainReg.Dispatch(context.Background(), req)
	if uresp.Error == nil || uresp.Error.Code != envelope.CodeUnsupported {
		t.Fatalf("expected unsupported, got %+v", uresp.Error)
	}
}
