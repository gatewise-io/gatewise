// Package connector provides factory for creating infrastructure connectors
// Community Edition: Only Kubernetes connector is available
package connector

import (
	"context"
	"fmt"
	"sync"

	"github.com/gatewise/gatewise/pkg/license"
)

// Factory creates and manages connectors
type Factory struct {
	mu         sync.RWMutex
	connectors map[ConnectorType]Connector
	configs    map[ConnectorType]*ConnectorConfig
	licenseMgr *license.Manager
}

// NewFactory creates a new connector factory
func NewFactory(licenseMgr *license.Manager) *Factory {
	return &Factory{
		connectors: make(map[ConnectorType]Connector),
		configs:    make(map[ConnectorType]*ConnectorConfig),
		licenseMgr: licenseMgr,
	}
}

// RegisterConfig adds a connector configuration
func (f *Factory) RegisterConfig(config *ConnectorConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	// Check license for enterprise connectors
	if !f.isConnectorAllowed(config.Type) {
		return fmt.Errorf("connector %s requires Gatewise Enterprise - upgrade at https://gatewise.io/enterprise", config.Type)
	}

	f.configs[config.Type] = config
	return nil
}

// isConnectorAllowed checks if the connector is allowed by license
func (f *Factory) isConnectorAllowed(connType ConnectorType) bool {
	switch connType {
	case TypeKubernetes:
		// Kubernetes connector is always allowed in Community Edition
		return true
	case TypeKafka, TypeKong:
		// Enterprise features - check license
		return f.licenseMgr.GetTier() == license.TierEnterprise
	default:
		return false
	}
}

// CreateConnector creates a connector based on configuration
func (f *Factory) CreateConnector(connType ConnectorType) (Connector, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	// Check if already created
	if conn, exists := f.connectors[connType]; exists {
		return conn, nil
	}

	// Get config
	config, exists := f.configs[connType]
	if !exists {
		// Auto-create default config for Kubernetes
		if connType == TypeKubernetes {
			config = &ConnectorConfig{
				Type:        TypeKubernetes,
				Mode:        ModeExternal,
				Enabled:     true,
				Credentials: make(map[string]string),
			}
			f.configs[connType] = config
		} else {
			return nil, fmt.Errorf("no configuration found for connector %s", connType)
		}
	}

	if !config.Enabled {
		return nil, fmt.Errorf("connector %s is disabled", connType)
	}

	// Check license before creating
	if !f.isConnectorAllowed(connType) {
		return nil, fmt.Errorf("%s connector requires Gatewise Enterprise license", connType)
	}

	// Create connector based on type
	var conn Connector
	var err error

	switch connType {
	case TypeKubernetes:
		conn, err = f.createK8sConnector(config)
	case TypeKafka:
		return nil, fmt.Errorf("kafka connector requires Gatewise Enterprise - upgrade at https://gatewise.io/enterprise")
	case TypeKong:
		return nil, fmt.Errorf("kong connector requires Gatewise Enterprise - upgrade at https://gatewise.io/enterprise")
	default:
		return nil, fmt.Errorf("unsupported connector type: %s", connType)
	}

	if err != nil {
		return nil, fmt.Errorf("failed to create %s connector: %w", connType, err)
	}

	// Initialize connector
	if err := conn.Initialize(context.Background()); err != nil {
		return nil, fmt.Errorf("failed to initialize %s connector: %w", connType, err)
	}

	f.connectors[connType] = conn
	return conn, nil
}

// createK8sConnector creates Kubernetes connector
func (f *Factory) createK8sConnector(config *ConnectorConfig) (Connector, error) {
	kubeconfig := config.Credentials["kubeconfig"]
	return NewK8sConnector(kubeconfig, config.Mode)
}

// GetConnector returns an existing connector
func (f *Factory) GetConnector(connType ConnectorType) (Connector, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	conn, exists := f.connectors[connType]
	return conn, exists
}

// ListConnectors returns all registered connectors
func (f *Factory) ListConnectors() []ConnectorInfo {
	f.mu.RLock()
	defer f.mu.RUnlock()

	infos := make([]ConnectorInfo, 0, len(f.connectors))
	for connType, conn := range f.connectors {
		infos = append(infos, ConnectorInfo{
			Type:      connType,
			Mode:      conn.Mode(),
			Available: true,
			Licensed:  f.isConnectorAllowed(connType),
		})
	}

	// Add info about unavailable Enterprise connectors
	if _, exists := f.connectors[TypeKafka]; !exists {
		infos = append(infos, ConnectorInfo{
			Type:      TypeKafka,
			Mode:      ModeExternal,
			Available: false,
			Licensed:  f.isConnectorAllowed(TypeKafka),
		})
	}
	if _, exists := f.connectors[TypeKong]; !exists {
		infos = append(infos, ConnectorInfo{
			Type:      TypeKong,
			Mode:      ModeExternal,
			Available: false,
			Licensed:  f.isConnectorAllowed(TypeKong),
		})
	}

	return infos
}

// CloseAll closes all connectors
func (f *Factory) CloseAll() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	var errs []error
	for connType, conn := range f.connectors {
		if err := conn.Close(); err != nil {
			errs = append(errs, fmt.Errorf("failed to close %s connector: %w", connType, err))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("errors closing connectors: %v", errs)
	}

	return nil
}

// ConnectorInfo provides information about a connector
type ConnectorInfo struct {
	Type      ConnectorType `json:"type"`
	Mode      ConnectorMode `json:"mode"`
	Available bool          `json:"available"`
	Licensed  bool          `json:"licensed"`
}
