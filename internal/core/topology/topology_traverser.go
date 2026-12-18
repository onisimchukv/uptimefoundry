// SPDX-License-Identifier: Apache-2.0

package topology

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/storage/postgres"
)

// TopologyTraverser handles graph traversal operations
type TopologyTraverser struct {
	agentRepo *postgres.AgentRepository
	relRepo   *postgres.RelationshipRepository
	cache     *topologyCache
}

// topologyCache is an in-memory cache for traversal results
type topologyCache struct {
	mu sync.RWMutex
	// agentID -> computed topology
	topologies map[string]*models.AgentTopology
	// agentID -> blast radius
	blastRadii map[string]*models.BlastRadiusResult
}

// NewTopologyTraverser creates a new topology traverser
func NewTopologyTraverser(agentRepo *postgres.AgentRepository, relRepo *postgres.RelationshipRepository) *TopologyTraverser {
	cache := &topologyCache{
		topologies: make(map[string]*models.AgentTopology),
		blastRadii: make(map[string]*models.BlastRadiusResult),
	}
	return &TopologyTraverser{
		agentRepo: agentRepo,
		relRepo:   relRepo,
		cache:     cache,
	}
}

// GetComputedTopology retrieves a pre-computed topology or computes it if needed
func (t *TopologyTraverser) GetComputedTopology(ctx context.Context, agentID string) (*models.AgentTopology, error) {
	// Check cache first
	t.cache.mu.RLock()
	if topo, ok := t.cache.topologies[agentID]; ok {
		t.cache.mu.RUnlock()
		return topo, nil
	}
	t.cache.mu.RUnlock()

	// Compute topology
	topo, err := t.computeTopology(ctx, agentID)
	if err != nil {
		return nil, err
	}

	// Cache the result
	t.cache.mu.Lock()
	t.cache.topologies[agentID] = topo
	t.cache.mu.Unlock()

	return topo, nil
}

// computeTopology computes the topology for an agent
func (t *TopologyTraverser) computeTopology(ctx context.Context, agentID string) (*models.AgentTopology, error) {
	topo := &models.AgentTopology{
		AgentID:        agentID,
		Neighbors:      make(map[string]*models.NeighborInfo),
		Dependencies:   make(map[string]*models.DependencyInfo),
		LastComputedAt: time.Now(),
	}

	// Get agent info
	agent, err := t.agentRepo.GetAgent(ctx, agentID)
	if err != nil {
		return nil, err
	}
	topo.Agent = agent

	// Get neighbors
	neighbors, err := t.relRepo.GetNeighbors(ctx, agentID)
	if err != nil {
		return nil, err
	}

	for targetID, neighbor := range neighbors {
		topo.Neighbors[targetID] = neighbor
	}

	// Get dependencies
	deps, err := t.relRepo.GetDependencies(ctx, agentID)
	if err != nil {
		return nil, err
	}

	for targetID, dep := range deps {
		topo.Dependencies[targetID] = dep
	}

	return topo, nil
}

// FindPath finds a path between two agents
func (t *TopologyTraverser) FindPath(ctx context.Context, startID, endID string) ([]string, error) {
	// BFS traversal
	queue := []string{startID}
	visited := make(map[string]bool)
	parent := make(map[string]string)
	visited[startID] = true

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		if current == endID {
			// Reconstruct path
			path := []string{}
			node := endID
			for node != "" {
				path = append([]string{node}, path...)
				node = parent[node]
			}
			return path, nil
		}

		// Get neighbors
		neighbors, err := t.relRepo.GetNeighbors(ctx, current)
		if err != nil {
			return nil, err
		}

		for targetID, _ := range neighbors {
			if !visited[targetID] {
				visited[targetID] = true
				parent[targetID] = current
				queue = append(queue, targetID)
			}
		}
	}

	return nil, fmt.Errorf("no path found")
}

// FindShortestPath finds the shortest path between two agents using BFS
func (t *TopologyTraverser) FindShortestPath(ctx context.Context, startID, endID string) ([]string, error) {
	return t.FindPath(ctx, startID, endID)
}

// GetReachableAgents gets all agents reachable from a starting agent
func (t *TopologyTraverser) GetReachableAgents(ctx context.Context, startID string, maxDepth int) ([]string, error) {
	visited := make(map[string]bool)
	queue := []string{startID}
	visited[startID] = true

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		// Get neighbors
		neighbors, err := t.relRepo.GetNeighbors(ctx, current)
		if err != nil {
			return nil, err
		}

		for targetID, _ := range neighbors {
			if !visited[targetID] {
				visited[targetID] = true
				queue = append(queue, targetID)
			}
		}

	}

	// Convert map to slice
	agents := make([]string, 0, len(visited))
	for agent := range visited {
		agents = append(agents, agent)
	}

	return agents, nil
}

// CalculateBlastRadius calculates the blast radius of an agent failure
func (t *TopologyTraverser) CalculateBlastRadius(ctx context.Context, agentID string) (*models.BlastRadiusResult, error) {
	// Check cache first
	t.cache.mu.RLock()
	if result, ok := t.cache.blastRadii[agentID]; ok {
		t.cache.mu.RUnlock()
		return result, nil
	}
	t.cache.mu.RUnlock()

	// Calculate blast radius
	result := &models.BlastRadiusResult{
		AgentID:         agentID,
		DirectImpact:    0,
		TransitiveImpact: 0,
		AffectedAgents:  make(map[string]*models.AffectedAgentInfo),
	}

	// Get all agents that depend on this agent
	dependents, err := t.relRepo.GetDependencies(ctx, agentID)
	if err != nil {
		return nil, err
	}

	for targetID, _ := range dependents {
		sourceID := targetID
		result.DirectImpact++
		result.TotalImpact++

		info := &models.AffectedAgentInfo{
			AgentID:       sourceID,
			AgentType:     models.AgentType(""),
			ImpactLevel:   "high",
			Relationships: []string{"DEPENDS_ON"},
		}
		result.AffectedAgents[sourceID] = info
	}

	// Cache the result
	t.cache.mu.Lock()
	t.cache.blastRadii[agentID] = result
	t.cache.mu.Unlock()

	return result, nil
}

// GetUpstreamAgents finds all upstream agents (agents that depend on the given agent)
func (t *TopologyTraverser) GetUpstreamAgents(ctx context.Context, agentID string, maxDepth int) ([]string, error) {
	visited := make(map[string]bool)
	queue := []string{agentID}
	visited[agentID] = true

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		// Get all agents that depend on current
		dependents, err := t.relRepo.GetDependencies(ctx, current)
		if err != nil {
			return nil, err
		}

		for targetID, _ := range dependents {
			sourceID := targetID
			if !visited[sourceID] {
				visited[sourceID] = true
				queue = append(queue, sourceID)
			}
		}
	}

	// Remove the starting agent from the list
	agents := make([]string, 0, len(visited)-1)
	for agentID := range visited {
		if agentID != agentID {
			agents = append(agents, agentID)
		}
	}

	return agents, nil
}

// GetDownstreamAgents finds all downstream agents (agents that the given agent depends on)
func (t *TopologyTraverser) GetDownstreamAgents(ctx context.Context, agentID string, maxDepth int) ([]string, error) {
	visited := make(map[string]bool)
	queue := []string{agentID}
	visited[agentID] = true

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		// Get all agents that current depends on
		deps, err := t.relRepo.GetDependencies(ctx, current)
		if err != nil {
			return nil, err
		}

		for targetID, _ := range deps {
			if !visited[targetID] {
				visited[targetID] = true
				queue = append(queue, targetID)
			}
		}
	}

	// Convert map to slice
	agents := make([]string, 0, len(visited))
	for agent := range visited {
		agents = append(agents, agent)
	}

	return agents, nil
}

// FindCriticalPath finds the critical path (longest dependency chain) from an agent
func (t *TopologyTraverser) FindCriticalPath(ctx context.Context, agentID string, maxDepth int) ([]string, error) {
	// BFS to find the longest path
	visited := make(map[string]bool)
	queue := []struct {
		node   string
		path   []string
		depth  int
	}{
		{agentID, []string{agentID}, 0},
	}

	var longestPath []string

	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]

		if len(item.path) > len(longestPath) {
			longestPath = item.path
		}

		if item.depth >= maxDepth {
			continue
		}

		// Get dependencies
		deps, err := t.relRepo.GetDependencies(ctx, item.node)
		if err != nil {
			return nil, err
		}

		for targetID, _ := range deps {
			if !visited[targetID] {
				visited[targetID] = true
				newPath := make([]string, len(item.path)+1)
				copy(newPath, item.path)
				newPath[len(item.path)] = targetID
				queue = append(queue, struct{ node string; path []string; depth int }{node: targetID, path: newPath, depth: item.depth + 1})
			}
		}
	}

	return longestPath, nil
}
