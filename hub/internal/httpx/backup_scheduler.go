package httpx

import (
	"context"
	"errors"

	"arkade/hub/internal/agentlink"
	"arkade/protocol/envelope"
)

type backupSchedRunner struct {
	reg *agentlink.Registry
	ops *agentlink.Ops
}

func (r *backupSchedRunner) IsOnline(agentID string) bool {
	return r.reg.IsOnline(agentID)
}

func (r *backupSchedRunner) RunBackup(ctx context.Context, agentID, stackName string, includeVolumes bool) error {
	_, ce := r.ops.ComposeBackup(ctx, agentID, envelope.ComposeBackupPayload{
		Name:           stackName,
		IncludeVolumes: includeVolumes,
	})
	if ce != nil {
		return errors.New(ce.Message)
	}
	return nil
}
