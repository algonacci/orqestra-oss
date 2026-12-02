package main

import (
	"log"

	"github.com/algonacci/orqestra-oss/store"
)

// mergeProjects merges duplicate projects that records sync brought from two
// devices (store/project_merge.go); on the writer goroutine, or at startup
// before it runs.
func mergeProjects(st *store.Store) (store.ProjectMerges, error) {
	return st.MergeDuplicateProjects(func(name string) string { return Tf("Project dobel digabung · %s", name) })
}

// applyProjectMerges follows merged project IDs in what lives in memory
// (session links, the task filter) and remembers which projects are merged
// duplicates, which the UI hides and saveProject does not compare names
// with. UI thread.
func (a *app) applyProjectMerges(res store.ProjectMerges) {
	for _, name := range res.Skipped {
		log.Printf("orqestra: projects named %q belong to different entities; not merged", name)
	}
	a.mergedProjects = res.Remap
	if n, ok := res.Remap[a.tasks.project]; ok {
		a.tasks.project = n
	}
	used := false
	for _, ch := range a.chats {
		for _, id := range ch.projects {
			used = used || res.Remap[id] != ""
		}
	}
	for _, l := range a.rec.waiting {
		for _, id := range l.Projects {
			used = used || res.Remap[id] != ""
		}
	}
	if used {
		a.remapIDs(res.Remap)
	}
}

// mergedDuplicate is a project merged into another one.
func (a *app) mergedDuplicate(id string) bool {
	return a.mergedProjects[id] != ""
}
