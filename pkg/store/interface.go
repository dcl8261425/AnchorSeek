// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package store

import "github.com/anchorseek/anchorseek/pkg/protocol"

// DomainTreeGroup represents a top-level collapsible group in the left "意图簇目录" sidebar.
type DomainTreeGroup struct {
	DomainGroup string             `json:"domain_group"`
	TotalNodes  int                `json:"total_nodes"`
	Clusters    []ClusterWithNodes `json:"clusters"`
}

type ClusterWithNodes struct {
	Cluster protocol.ClusterRecord `json:"cluster"`
	Nodes   []protocol.NodeRecord  `json:"nodes"`
}

// Store abstracts persistence so Win/Mac/Linux desktop uses zero-CGO modernc.org/sqlite
// while Android gomobile injects native Android OS C-SQLite with 0-KB binary bloat.
type Store interface {
	Close() error

	// Tree & Retrieval
	ListDomainTree() ([]DomainTreeGroup, error)
	GetCluster(clusterID string) (*ClusterWithNodes, error)
	GetNode(nodeID string) (*protocol.NodeRecord, error)
	SearchAnchorsFTS(keywords []string, limit int) ([]protocol.AnchorCapsule, error)
	LookupKnownEntityURLs(query string) map[string]string
	BuildContextEnvelope(mode string, activeClusterID, focusedNodeID string) (protocol.ContextEnvelope, error)

	// Mutations & Memory Delta Application
	CreateEmptyCluster(domainGroup, clusterTitle string) (*protocol.ClusterRecord, error)
	ApplySearchOutcome(rawQuery, refinedQuery string, blocks []protocol.NDJSONBlock, delta *protocol.NDJSONBlock, verifiedModels []string, incognito bool) (*protocol.NodeRecord, error)
	UpdateStepCheckState(nodeID string, checkedSteps []int) error
	ReorderNode(nodeID string, newSortOrder int, newParentID *string) error
	MoveNodeToCluster(nodeID, targetClusterID string) error
	SplitNodeToNewCluster(nodeID, newDomainGroup, newClusterTitle string) (*protocol.ClusterRecord, error)
	MergeClusters(sourceClusterID, targetClusterID string) error
	RenameNode(nodeID, newChapterTitle string) error
	RenameCluster(clusterID, newDomainGroup, newTitle string) error
	RenameDomainGroup(oldGroup, newGroup string) error
	SoftDeleteNode(nodeID string) error
	SoftDeleteCluster(clusterID string) error

	// Profile Glass-Box Sovereignty & Rollback
	GetProfileState() (protocol.ProfileState, error)
	SaveProfileState(state protocol.ProfileState) error
	ListProfileSnapshots(limit int) ([]protocol.ProfileState, error)
	RollbackProfile(version int64) error

	// Sharing, Decentralized Trusted Hubs (`AnchorHub/1.0`), Backup & Bidirectional ULID Sync
	ExportShareableAnchorPack(clusterID string) (protocol.AnchorPack, error)
	ImportShareableAnchorPack(pack protocol.AnchorPack) (*protocol.ClusterRecord, error)
	SyncImportedAnchorPack(pack protocol.AnchorPack, remoteUpdatedAtMS int64) (*protocol.ClusterRecord, protocol.SyncPackResult, error)
	ListImportedPackStates() (map[string]protocol.ImportedPackState, error)
	ListTrustedHubs() ([]protocol.TrustedHubRecord, error)
	UpsertTrustedHub(hub protocol.TrustedHubRecord) error
	DeleteTrustedHub(hubID string) error
	ExportPrivateBackup() (protocol.PrivateFullBackup, error)
	ImportPrivateBackup(backup protocol.PrivateFullBackup) error
	ExportSyncPayload(deviceID, deviceName string, providers []protocol.ProviderConfig, forceClone bool) (protocol.SyncPayload, error)
	MergeSyncPayload(incoming protocol.SyncPayload) (mergedClusters int, mergedNodes int, err error)
}
