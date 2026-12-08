package agentlink

// ops_compose_backup.go 封装编排历史备份管理（列表/删除/恢复/分片下载）的 Agent RPC 调用。

import (
	"context"

	"arkade/protocol/envelope"
)

// ComposeBackupList 列出目标 Agent 上某个编排的历史备份。
func (o *Ops) ComposeBackupList(ctx context.Context, agentID string, req envelope.ComposeBackupListPayload) (envelope.ComposeBackupListResult, *ConnError) {
	var out envelope.ComposeBackupListResult
	raw, cerr := o.reg.Call(ctx, agentID, envelope.MethodComposeBackupList, req)
	if cerr != nil {
		return out, cerr
	}
	if err := decodeInto(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ComposeBackupDelete 删除目标 Agent 上某个编排的指定历史备份。
func (o *Ops) ComposeBackupDelete(ctx context.Context, agentID string, req envelope.ComposeBackupDeletePayload) (envelope.ComposeBackupDeleteResult, *ConnError) {
	var out envelope.ComposeBackupDeleteResult
	raw, cerr := o.reg.Call(ctx, agentID, envelope.MethodComposeBackupDelete, req)
	if cerr != nil {
		return out, cerr
	}
	if err := decodeInto(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ComposeBackupRestore 从目标 Agent 本机的历史备份恢复编排配置与可选数据卷。
func (o *Ops) ComposeBackupRestore(ctx context.Context, agentID string, req envelope.ComposeBackupRestorePayload) (envelope.ComposeBackupRestoreResult, *ConnError) {
	var out envelope.ComposeBackupRestoreResult
	raw, cerr := o.reg.Call(ctx, agentID, envelope.MethodComposeBackupRestore, req)
	if cerr != nil {
		return out, cerr
	}
	if err := decodeInto(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ComposeBackupArchive 分片读取指定历史备份的 .tar.gz 归档。
func (o *Ops) ComposeBackupArchive(ctx context.Context, agentID string, req envelope.ComposeBackupArchiveChunkPayload) (envelope.ComposeBackupArchiveChunkResult, *ConnError) {
	var out envelope.ComposeBackupArchiveChunkResult
	raw, cerr := o.reg.Call(ctx, agentID, envelope.MethodComposeBackupArchive, req)
	if cerr != nil {
		return out, cerr
	}
	if err := decodeInto(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ComposeBackupImportInit 初始化向目标 Agent 上传编排备份归档（.tar.gz）的会话。
func (o *Ops) ComposeBackupImportInit(ctx context.Context, agentID string, req envelope.ComposeBackupImportInitPayload) (envelope.ComposeBackupImportInitResult, *ConnError) {
	var out envelope.ComposeBackupImportInitResult
	raw, cerr := o.reg.Call(ctx, agentID, envelope.MethodComposeBackupImportInit, req)
	if cerr != nil {
		return out, cerr
	}
	if err := decodeInto(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ComposeBackupImportChunk 分片上传编排备份归档字节。
func (o *Ops) ComposeBackupImportChunk(ctx context.Context, agentID string, req envelope.ComposeBackupImportChunkPayload) (envelope.ComposeBackupImportChunkResult, *ConnError) {
	var out envelope.ComposeBackupImportChunkResult
	raw, cerr := o.reg.Call(ctx, agentID, envelope.MethodComposeBackupImportChunk, req)
	if cerr != nil {
		return out, cerr
	}
	if err := decodeInto(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ComposeBackupImportCommit 提交已上传的备份归档，由 Agent 校验解包并可选立即恢复。
func (o *Ops) ComposeBackupImportCommit(ctx context.Context, agentID string, req envelope.ComposeBackupImportCommitPayload) (envelope.ComposeBackupImportCommitResult, *ConnError) {
	var out envelope.ComposeBackupImportCommitResult
	raw, cerr := o.reg.Call(ctx, agentID, envelope.MethodComposeBackupImportCommit, req)
	if cerr != nil {
		return out, cerr
	}
	if err := decodeInto(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ComposeBackupImportAbort 中断备份上传并清理 Agent 侧临时文件。
func (o *Ops) ComposeBackupImportAbort(ctx context.Context, agentID string, req envelope.ComposeBackupImportAbortPayload) (envelope.ComposeBackupImportAbortResult, *ConnError) {
	var out envelope.ComposeBackupImportAbortResult
	raw, cerr := o.reg.Call(ctx, agentID, envelope.MethodComposeBackupImportAbort, req)
	if cerr != nil {
		return out, cerr
	}
	if err := decodeInto(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}
