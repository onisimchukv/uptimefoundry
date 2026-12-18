// SPDX-License-Identifier: Apache-2.0

package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/auth"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/core/ports"
	"github.com/onisimchukv/uptimefoundry/internal/storage/postgres"
)

// MockAgentRepository implements ports.AgentRepository for testing
type MockAgentRepository struct {
	agents map[string]*models.Agent
}

func (m *MockAgentRepository) Create(config *models.AgentConfig, name, description string) (*models.Agent, error) {
	id := "test-agent-id"
	agent := &models.Agent{
		ID:            id,
		Name:          name,
		Description:   description,
		Config:        config,
		Enabled:       true,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
		LastSeenAt:    time.Now(),
		Status:        models.AgentStatusActive,
	}
	m.agents[id] = agent
	return agent, nil
}

func (m *MockAgentRepository) GetByID(id string) (*models.Agent, error) {
	agent, ok := m.agents[id]
	if !ok {
		return nil, postgres.ErrAgentNotFound
	}
	return agent, nil
}

func (m *MockAgentRepository) GetByConfig(configID string) (*models.Agent, error) {
	for _, agent := range m.agents {
		if agent.Config.ConfigID == configID {
			return agent, nil
		}
	}
	return nil, postgres.ErrAgentNotFound
}

func (m *MockAgentRepository) List() ([]*models.Agent, error) {
	agents := make([]*models.Agent, 0, len(m.agents))
	for _, agent := range m.agents {
		agents = append(agents, agent)
	}
	return agents, nil
}

func (m *MockAgentRepository) UpdateStatus(id string, status models.AgentStatus) error {
	if agent, ok := m.agents[id]; ok {
		agent.Status = status
		agent.UpdatedAt = time.Now()
	}
	return nil
}

func (m *MockAgentRepository) Delete(id string) error {
	delete(m.agents, id)
	return nil
}

// MockMetricRepository implements ports.MetricRepository for testing
type MockMetricRepository struct {
	metrics map[string]interface{}
}

func (m *MockMetricRepository) Create(metric *models.Metric) error {
	m.metrics[metric.ID] = metric
	return nil
}

func (m *MockMetricRepository) GetByID(id string) (*models.Metric, error) {
	metric, ok := m.metrics[id]
	if !ok {
		return nil, postgres.ErrMetricNotFound
	}
	return metric, nil
}

func (m *MockMetricRepository) List(agentID string, limit, offset int) ([]*models.Metric, error) {
	metrics := make([]*models.Metric, 0, len(m.metrics))
	for _, metric := range m.metrics {
		if metric.AgentID == agentID {
			metrics = append(metrics, metric)
		}
	}
	if offset < len(metrics) {
		metrics = metrics[offset:]
	}
	if limit > 0 && len(metrics) > limit {
		metrics = metrics[:limit]
	}
	return metrics, nil
}

func (m *MockMetricRepository) Delete(id string) error {
	delete(m.metrics, id)
	return nil
}

// MockLogRepository implements ports.LogRepository for testing
type MockLogRepository struct {
	logs map[string]interface{}
}

func (m *MockLogRepository) Create(log *models.Log) error {
	m.logs[log.ID] = log
	return nil
}

func (m *MockLogRepository) GetByID(id string) (*models.Log, error) {
	log, ok := m.logs[id]
	if !ok {
		return nil, postgres.ErrLogNotFound
	}
	return log, nil
}

func (m *MockLogRepository) List(agentID string, limit, offset int) ([]*models.Log, error) {
	logs := make([]*models.Log, 0, len(m.logs))
	for _, log := range m.logs {
		if log.AgentID == agentID {
			logs = append(logs, log)
		}
	}
	if offset < len(logs) {
		logs = logs[offset:]
	}
	if limit > 0 && len(logs) > limit {
		logs = logs[:limit]
	}
	return logs, nil
}

func (m *MockLogRepository) Delete(id string) error {
	delete(m.logs, id)
	return nil
}

// MockConfigRepository implements ports.ConfigRepository for testing
type MockConfigRepository struct {
	configs map[string]*models.Config
}

func (m *MockConfigRepository) Create(config *models.Config) error {
	m.configs[config.ID] = config
	return nil
}

func (m *MockConfigRepository) GetByID(id string) (*models.Config, error) {
	config, ok := m.configs[id]
	if !ok {
		return nil, postgres.ErrConfigNotFound
	}
	return config, nil
}

func (m *MockConfigRepository) List() ([]*models.Config, error) {
	configs := make([]*models.Config, 0, len(m.configs))
	for _, config := range m.configs {
		configs = append(configs, config)
	}
	return configs, nil
}

func (m *MockConfigRepository) Delete(id string) error {
	delete(m.configs, id)
	return nil
}

// MockInvestigationRepository implements ports.InvestigationRepository for testing
type MockInvestigationRepository struct {
	investigations map[string]*models.Investigation
}

func (m *MockInvestigationRepository) Create(investigation *models.Investigation) error {
	m.investigations[investigation.ID] = investigation
	return nil
}

func (m *MockInvestigationRepository) GetByID(id string) (*models.Investigation, error) {
	investigation, ok := m.investigations[id]
	if !ok {
		return nil, postgres.ErrInvestigationNotFound
	}
	return investigation, nil
}

func (m *MockInvestigationRepository) List(agentID string, limit, offset int) ([]*models.Investigation, error) {
	investigations := make([]*models.Investigation, 0, len(m.investigations))
	for _, investigation := range m.investigations {
		if investigation.AgentID == agentID {
			investigations = append(investigations, investigation)
		}
	}
	if offset < len(investigations) {
		investigations = investigations[offset:]
	}
	if limit > 0 && len(investigations) > limit {
		investigations = investigations[:limit]
	}
	return investigations, nil
}

func (m *MockInvestigationRepository) Delete(id string) error {
	delete(m.investigations, id)
	return nil
}

// MockEventRepository implements ports.EventRepository for testing
type MockEventRepository struct {
	events map[string]interface{}
}

func (m *MockEventRepository) Create(event *models.Event) error {
	m.events[event.ID] = event
	return nil
}

func (m *MockEventRepository) GetByID(id string) (*models.Event, error) {
	event, ok := m.events[id]
	if !ok {
		return nil, postgres.ErrEventNotFound
	}
	return event, nil
}

func (m *MockEventRepository) List(agentID string, limit, offset int) ([]*models.Event, error) {
	events := make([]*models.Event, 0, len(m.events))
	for _, event := range m.events {
		if event.AgentID == agentID {
			events = append(events, event)
		}
	}
	if offset < len(events) {
		events = events[offset:]
	}
	if limit > 0 && len(events) > limit {
		events = events[:limit]
	}
	return events, nil
}

func (m *MockEventRepository) Delete(id string) error {
	delete(m.events, id)
	return nil
}

// MockAlertRepository implements ports.AlertRepository for testing
type MockAlertRepository struct {
	alerts map[string]*models.Alert
}

func (m *MockAlertRepository) Create(alert *models.Alert) error {
	m.alerts[alert.ID] = alert
	return nil
}

func (m *MockAlertRepository) GetByID(id string) (*models.Alert, error) {
	alert, ok := m.alerts[id]
	if !ok {
		return nil, postgres.ErrAlertNotFound
	}
	return alert, nil
}

func (m *MockAlertRepository) List(agentID string, limit, offset int) ([]*models.Alert, error) {
	alerts := make([]*models.Alert, 0, len(m.alerts))
	for _, alert := range m.alerts {
		if alert.AgentID == agentID {
			alerts = append(alerts, alert)
		}
	}
	if offset < len(alerts) {
		alerts = alerts[offset:]
	}
	if limit > 0 && len(alerts) > limit {
		alerts = alerts[:limit]
	}
	return alerts, nil
}

func (m *MockAlertRepository) Delete(id string) error {
	delete(m.alerts, id)
	return nil
}

// MockSubscriptionRepository implements ports.SubscriptionRepository for testing
type MockSubscriptionRepository struct {
	subscriptions map[string]*models.Subscription
}

func (m *MockSubscriptionRepository) Create(subscription *models.Subscription) error {
	m.subscriptions[subscription.ID] = subscription
	return nil
}

func (m *MockSubscriptionRepository) GetByID(id string) (*models.Subscription, error) {
	subscription, ok := m.subscriptions[id]
	if !ok {
		return nil, postgres.ErrSubscriptionNotFound
	}
	return subscription, nil
}

func (m *MockSubscriptionRepository) List(agentID string, limit, offset int) ([]*models.Subscription, error) {
	subscriptions := make([]*models.Subscription, 0, len(m.subscriptions))
	for _, subscription := range m.subscriptions {
		if subscription.AgentID == agentID {
			subscriptions = append(subscriptions, subscription)
		}
	}
	if offset < len(subscriptions) {
		subscriptions = subscriptions[offset:]
	}
	if limit > 0 && len(subscriptions) > limit {
		subscriptions = subscriptions[:limit]
	}
	return subscriptions, nil
}

func (m *MockSubscriptionRepository) Delete(id string) error {
	delete(m.subscriptions, id)
	return nil
}

// MockConfigHandler implements ports.ConfigHandler for testing
type MockConfigHandler struct {
	repo ports.ConfigRepository
}

func (m *MockConfigHandler) List() ([]*models.Config, error) {
	return m.repo.List()
}

func (m *MockConfigHandler) Get(id string) (*models.Config, error) {
	return m.repo.GetByID(id)
}

func (m *MockConfigHandler) Create(name, description, content, agentID, targetID string) (*models.Config, error) {
	config := &models.Config{
		ID:          "test-config-id",
		Name:        name,
		Description: description,
		Content:     content,
		AgentID:     agentID,
		TargetID:    targetID,
		Enabled:     true,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	return m.repo.Create(config)
}

func (m *MockConfigHandler) Delete(id string) error {
	return m.repo.Delete(id)
}

// MockAgentHandler implements ports.AgentHandler for testing
type MockAgentHandler struct {
	repo ports.AgentRepository
}

func (m *MockAgentHandler) List() ([]*models.Agent, error) {
	return m.repo.List()
}

func (m *MockAgentHandler) Get(id string) (*models.Agent, error) {
	return m.repo.GetByID(id)
}

func (m *MockAgentHandler) Create(name, description string, config *models.AgentConfig) (*models.Agent, error) {
	return m.repo.Create(config, name, description)
}

func (m *MockAgentHandler) Delete(id string) error {
	return m.repo.Delete(id)
}

func (m *MockAgentHandler) UpdateStatus(id string, status models.AgentStatus) error {
	return m.repo.UpdateStatus(id, status)
}

// MockMetricsHandler implements ports.MetricsHandler for testing
type MockMetricsHandler struct {
	repo ports.MetricRepository
}

func (m *MockMetricsHandler) List(agentID string, limit, offset int) ([]*models.Metric, error) {
	return m.repo.List(agentID, limit, offset)
}

func (m *MockMetricsHandler) Get(agentID, metricID string) (*models.Metric, error) {
	return m.repo.GetByID(metricID)
}

func (m *MockMetricsHandler) Create(agentID, metricType, value string, timestamp time.Time) error {
	metric := &models.Metric{
		ID:            "test-metric-id",
		AgentID:       agentID,
		MetricType:    metricType,
		Value:         value,
		Timestamp:     timestamp,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	return m.repo.Create(metric)
}

// MockLogsHandler implements ports.LogsHandler for testing
type MockLogsHandler struct {
	repo ports.LogRepository
}

func (m *MockLogsHandler) List(agentID string, limit, offset int) ([]*models.Log, error) {
	return m.repo.List(agentID, limit, offset)
}

func (m *MockLogsHandler) Get(agentID, logID string) (*models.Log, error) {
	return m.repo.GetByID(logID)
}

func (m *MockLogsHandler) Create(agentID, logType, message string, timestamp time.Time) error {
	log := &models.Log{
		ID:            "test-log-id",
		AgentID:       agentID,
		LogType:       logType,
		Message:       message,
		Timestamp:     timestamp,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	return m.repo.Create(log)
}
