package handler

// compose_backup.go 注册编排历史备份生命周期（列表/删除/恢复/分片下载）的 Agent 侧处理器。

import (
	"context"
	"encoding/json"

	"arkade/agent/internal/compose"
	"arkade/protocol/envelope"
)

func newComposeBackupListHandler(mgr *compose.Manager) Handler {
	return func(_ context.Context, payload []byte) (any, error) {
		var p envelope.ComposeBackupListPayload
		if len(payload) == 0 || string(payload) == "null" {
			return nil, badRequestf("缺少载荷：需要 name")
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, badRequestf("载荷格式错误: %v", err)
		}
		name, nerr := normalizeComposeName(p.Name)
		if nerr != nil {
			return nil, nerr
		}
		list, err := mgr.ListBackups(name)
		if err != nil {
			return nil, badRequestf("%v", err)
		}
		items := make([]envelope.ComposeBackupRecord, 0, len(list))
		for _, item := range list {
			items = append(items, envelope.ComposeBackupRecord{
				ID:           item.ID,
				Name:         item.Name,
				CreatedAt:    item.CreatedAt,
				SizeBytes:    item.SizeBytes,
				Files:        item.Files,
				Volumes:      item.Volumes,
				HasEnv:       item.HasEnv,
				ConfigHash:   item.ConfigHash,
				VolumeFailed: item.VolumeFailed,
			})
		}
		return envelope.ComposeBackupListResult{Name: name, Backups: items}, nil
	}
}

func newComposeBackupDeleteHandler(mgr *compose.Manager) Handler {
	return func(ctx context.Context, payload []byte) (any, error) {
		var p envelope.ComposeBackupDeletePayload
		if len(payload) == 0 || string(payload) == "null" {
			return nil, badRequestf("缺少载荷：需要 name 与 backup_id")
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, badRequestf("载荷格式错误: %v", err)
		}
		name, nerr := normalizeComposeName(p.Name)
		if nerr != nil {
			return nil, nerr
		}
		if err := compose.ValidateBackupID(p.BackupID); err != nil {
			return nil, badRequestf("%v", err)
		}
		if err := mgr.DeleteBackup(ctx, name, p.BackupID); err != nil {
			return nil, badRequestf("%v", err)
		}
		return envelope.ComposeBackupDeleteResult{
			Name:     name,
			BackupID: p.BackupID,
			Deleted:  true,
		}, nil
	}
}

func newComposeBackupRestoreHandler(mgr *compose.Manager) Handler {
	return func(ctx context.Context, payload []byte) (any, error) {
		var p envelope.ComposeBackupRestorePayload
		if len(payload) == 0 || string(payload) == "null" {
			return nil, badRequestf("缺少载荷：需要 name 与 backup_id")
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, badRequestf("载荷格式错误: %v", err)
		}
		name, nerr := normalizeComposeName(p.Name)
		if nerr != nil {
			return nil, nerr
		}
		if err := compose.ValidateBackupID(p.BackupID); err != nil {
			return nil, badRequestf("%v", err)
		}
		res, err := mgr.RestoreBackup(ctx, name, p.BackupID, compose.BackupRestoreOptions{
			RestoreVolumes:    p.RestoreVolumes,
			StopBeforeRestore: p.StopBeforeRestore,
			Confirmation:      p.Confirmation,
		})
		if err != nil {
			return nil, badRequestf("%v", err)
		}
		return envelope.ComposeBackupRestoreResult{
			Name:            res.Name,
			BackupID:        res.BackupID,
			ConfigHash:      res.ConfigHash,
			Content:         res.Content,
			EnvContent:      res.EnvContent,
			RestoredFiles:   res.RestoredFiles,
			RestoredVolumes: res.RestoredVolumes,
			Warnings:        res.Warnings,
		}, nil
	}
}

func newComposeBackupArchiveHandler(mgr *compose.Manager) Handler {
	return func(_ context.Context, payload []byte) (any, error) {
		var p envelope.ComposeBackupArchiveChunkPayload
		if len(payload) == 0 || string(payload) == "null" {
			return nil, badRequestf("缺少载荷：需要 name 与 backup_id")
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, badRequestf("载荷格式错误: %v", err)
		}
		name, nerr := normalizeComposeName(p.Name)
		if nerr != nil {
			return nil, nerr
		}
		if err := compose.ValidateBackupID(p.BackupID); err != nil {
			return nil, badRequestf("%v", err)
		}
		chunk, err := mgr.ReadBackupArchiveChunk(name, p.BackupID, p.Offset, p.MaxBytes)
		if err != nil {
			return nil, badRequestf("%v", err)
		}
		return envelope.ComposeBackupArchiveChunkResult{
			BackupID:   chunk.BackupID,
			Offset:     chunk.Offset,
			TotalBytes: chunk.TotalBytes,
			DataBase64: chunk.DataBase64,
			EOF:        chunk.EOF,
		}, nil
	}
}
