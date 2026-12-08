package main

import (
	"maps"
	"slices"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
	"github.com/krukmat/virtual-ai-datacenter/internal/store"
)

func selectModelOptions(request *horde.Request, authorization taskAuthorization, profile profiles.Profile,
	manifest contracts.TaskManifest, destination horde.Destination) error {
	var manifestWorkers []string
	for _, allowed := range manifest.Requirements.DataPolicy.Destinations {
		if allowed.ServiceID == destination.Instance {
			manifestWorkers = allowed.WorkerIDs
			break
		}
	}
	options := profile.CompatibleOptions(destination.Instance, destination.Account,
		uint64(request.MaxContextLength), uint64(request.MaxCompletionTokens))
	workersByModel := make(map[string][]string)
	hasCompatibleWorker := false
	for _, option := range options {
		worker := option.WorkerID
		if !slices.Contains(request.WorkerIDs, worker) || !slices.Contains(manifestWorkers, worker) ||
			!slices.Contains(authorization.AvailableWorkers, worker) {
			continue
		}
		hasCompatibleWorker = true
		quote := authorization.ModelKudos[option.Model]
		if quote > 0 && quote <= request.MaxKudos && uint64(quote) <= manifest.Budget.MaxCredit.Amount {
			workersByModel[option.Model] = append(workersByModel[option.Model], worker)
		}
	}
	if len(workersByModel) == 0 {
		if hasCompatibleWorker {
			return store.ErrLeaseBudget
		}
		return store.ErrModelIncompatible
	}

	models := coveringModels(workersByModel)
	workers := make(map[string]bool)
	for _, model := range models {
		eligible := workersByModel[model]
		slices.Sort(eligible)
		for _, worker := range eligible {
			workers[worker] = true
			request.WorkerModels = append(request.WorkerModels, horde.WorkerModel{WorkerID: worker, Model: model})
		}
	}
	request.Models = models
	request.WorkerIDs = slices.Sorted(maps.Keys(workers))
	request.MaxKudos, _ = horde.MaxModelKudos(models, authorization.ModelKudos)
	return nil
}

// coveringModels keeps every option up to Horde's limit. Above the limit it
// favors each model that adds the most workers, with ties broken by name.
func coveringModels(workersByModel map[string][]string) []string {
	models := slices.Sorted(maps.Keys(workersByModel))
	if len(models) <= 5 {
		return models
	}
	selected := make([]string, 0, 5)
	covered := make(map[string]bool)
	for len(selected) < 5 {
		best, gain := 0, -1
		for i, model := range models {
			added := 0
			for _, worker := range workersByModel[model] {
				if !covered[worker] {
					added++
				}
			}
			if added > gain {
				best, gain = i, added
			}
		}
		model := models[best]
		selected = append(selected, model)
		for _, worker := range workersByModel[model] {
			covered[worker] = true
		}
		models = slices.Delete(models, best, best+1)
	}
	slices.Sort(selected)
	return selected
}
