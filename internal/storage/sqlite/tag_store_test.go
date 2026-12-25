package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

func TestTagEnsureRenameNormalizationAndFTSRefresh(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	ensured, err := env.tagService.Ensure(ctx, env.principal, []string{"#Work", " work "})
	if err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	if len(ensured) != 1 || ensured[0].Name != "Work" || ensured[0].NormalizedKey != "work" || ensured[0].Revision != 1 {
		t.Fatalf("ensured tags = %+v", ensured)
	}
	again, err := env.tagService.Ensure(ctx, env.principal, []string{"WORK"})
	if err != nil {
		t.Fatalf("second Ensure() error = %v", err)
	}
	if len(again) != 1 || again[0].ID != ensured[0].ID || again[0].Revision != 1 {
		t.Fatalf("ensure is not idempotent: first=%+v second=%+v", ensured, again)
	}
	if len(env.events(env.principal.WorkspaceID(), outbox.TopicTagCreated)) != 1 {
		t.Fatalf("tag.created events = %d, want 1", len(env.events(env.principal.WorkspaceID(), outbox.TopicTagCreated)))
	}

	item, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Tracked task",
		TagNames: []string{"work"},
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if len(item.Tags) != 1 || item.Tags[0].ID != ensured[0].ID || item.Tags[0].Revision != 1 {
		t.Fatalf("Todo tags = %+v", item.Tags)
	}
	if titles := env.titlesForQuery("work"); len(titles) != 1 || titles[0] != "Tracked task" {
		t.Fatalf("search work = %#v", titles)
	}

	env.clock.Advance(2 * time.Second)
	renamed, err := env.tagService.Rename(ctx, env.principal, ensured[0].ID, ensured[0].Revision, " project   漢字 ")
	if err != nil {
		t.Fatalf("Rename() error = %v", err)
	}
	if renamed.Name != "project 漢字" || renamed.NormalizedKey != "project 漢字" || renamed.Revision != 2 {
		t.Fatalf("renamed tag = %+v", renamed)
	}
	listed, err := env.todoService.List(ctx, env.principal, todo.ListInput{Limit: 10})
	if err != nil {
		t.Fatalf("List() after rename error = %v", err)
	}
	if len(listed.Items) != 1 || len(listed.Items[0].Tags) != 1 || listed.Items[0].Tags[0].Revision != renamed.Revision {
		t.Fatalf("listed Todo tags after rename = %+v", listed.Items)
	}
	if titles := env.titlesForQuery("work"); len(titles) != 0 {
		t.Fatalf("old tag still searchable: %#v", titles)
	}
	if titles := env.titlesForQuery("project"); len(titles) != 1 || titles[0] != "Tracked task" {
		t.Fatalf("search project = %#v", titles)
	}
	if titles := env.titlesForQuery("漢字"); len(titles) != 1 || titles[0] != "Tracked task" {
		t.Fatalf("search Chinese tag = %#v", titles)
	}
	renameEvents := env.events(env.principal.WorkspaceID(), outbox.TopicTagRenamed)
	if len(renameEvents) != 1 {
		t.Fatalf("tag.renamed events = %d, want 1", len(renameEvents))
	}
	var renamePayload outbox.TagEventPayload
	if err := json.Unmarshal(renameEvents[0].Payload, &renamePayload); err != nil {
		t.Fatalf("decode tag.renamed payload: %v", err)
	}
	if renamePayload.TagID != renamed.ID.String() || renamePayload.NormalizedKey != "project 漢字" {
		t.Fatalf("tag.renamed payload = %+v", renamePayload)
	}
	if len(renamePayload.AffectedTodoIDs) != 1 || renamePayload.AffectedTodoIDs[0] != item.ID.String() {
		t.Fatalf("tag.renamed affected Todos = %v, want %s", renamePayload.AffectedTodoIDs, item.ID)
	}

	other, err := env.tagService.Ensure(ctx, env.principal, []string{"Other"})
	if err != nil || len(other) != 1 {
		t.Fatalf("Ensure(Other) = %+v, err = %v", other, err)
	}
	if _, err := env.tagService.Rename(ctx, env.principal, renamed.ID, renamed.Revision, "OTHER"); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("conflicting Rename() error = %v, want ErrConflict", err)
	}
	tags := env.tagsByKey()
	if _, ok := tags["project 漢字"]; !ok {
		t.Fatalf("conflicting rename changed tag state: %+v", tags)
	}
}

func TestTagReorderPersistsOrderAndRevision(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	ensured, err := env.tagService.Ensure(ctx, env.principal, []string{"Zeta", "Alpha", "Beta"})
	if err != nil || len(ensured) != 3 {
		t.Fatalf("Ensure() = %+v, err = %v", ensured, err)
	}
	if _, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Ordered tags",
		TagNames: []string{"Zeta", "Alpha", "Beta"},
	}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	before, err := env.tagService.ListCollection(ctx, env.principal)
	if err != nil {
		t.Fatalf("ListCollection() error = %v", err)
	}
	if before.Revision != 2 {
		t.Fatalf("initial order revision = %d, want 2", before.Revision)
	}
	if got := []string{before.Items[0].Name, before.Items[1].Name, before.Items[2].Name}; got[0] != "Zeta" || got[1] != "Alpha" || got[2] != "Beta" {
		t.Fatalf("initial order = %v, want [Zeta Alpha Beta]", got)
	}

	ordered := []platform.ID{before.Items[2].ID, before.Items[0].ID, before.Items[1].ID}
	after, err := env.tagService.Reorder(ctx, env.principal, ordered, before.Revision)
	if err != nil {
		t.Fatalf("Reorder() error = %v", err)
	}
	if after.Revision != 3 {
		t.Fatalf("reordered revision = %d, want 3", after.Revision)
	}
	if got := []string{after.Items[0].Name, after.Items[1].Name, after.Items[2].Name}; got[0] != "Beta" || got[1] != "Zeta" || got[2] != "Alpha" {
		t.Fatalf("reordered tags = %v, want [Beta Zeta Alpha]", got)
	}
	if _, err := env.tagService.Reorder(ctx, env.principal, ordered, before.Revision); !errors.Is(err, platform.ErrRevisionConflict) {
		t.Fatalf("stale Reorder() error = %v, want ErrRevisionConflict", err)
	}

	page, err := env.todoService.List(ctx, env.principal, todo.ListInput{Limit: 10})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(page.Items) != 1 || len(page.Items[0].Tags) != 3 {
		t.Fatalf("listed Todo tags = %+v", page.Items)
	}
	if got := []string{page.Items[0].Tags[0].Name, page.Items[0].Tags[1].Name, page.Items[0].Tags[2].Name}; got[0] != "Beta" || got[1] != "Zeta" || got[2] != "Alpha" {
		t.Fatalf("Todo tag order = %v, want [Beta Zeta Alpha]", got)
	}

	events := env.events(env.principal.WorkspaceID(), outbox.TopicTagOrderUpdated)
	if len(events) != 1 {
		t.Fatalf("tag.order-updated events = %d, want 1", len(events))
	}
	var payload outbox.TagOrderPayload
	if err := json.Unmarshal(events[0].Payload, &payload); err != nil {
		t.Fatalf("decode tag.order-updated payload: %v", err)
	}
	if payload.Revision != 3 || len(payload.TagIDs) != 3 || payload.TagIDs[0] != ordered[0].String() {
		t.Fatalf("tag.order-updated payload = %+v", payload)
	}
}

func TestTagMutationsRequireCurrentRevision(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	ensuredA, err := env.tagService.Ensure(ctx, env.principal, []string{"Revision A"})
	if err != nil || len(ensuredA) != 1 {
		t.Fatalf("Ensure(A) = %+v, err = %v", ensuredA, err)
	}
	ensuredB, err := env.tagService.Ensure(ctx, env.principal, []string{"Revision B"})
	if err != nil || len(ensuredB) != 1 {
		t.Fatalf("Ensure(B) = %+v, err = %v", ensuredB, err)
	}
	ensuredC, err := env.tagService.Ensure(ctx, env.principal, []string{"Revision C"})
	if err != nil || len(ensuredC) != 1 {
		t.Fatalf("Ensure(C) = %+v, err = %v", ensuredC, err)
	}
	a := ensuredA[0]
	b := ensuredB[0]
	c := ensuredC[0]

	renamed, err := env.tagService.Rename(ctx, env.principal, a.ID, a.Revision, "Revision A2")
	if err != nil {
		t.Fatalf("Rename() error = %v", err)
	}
	if renamed.Revision != 2 {
		t.Fatalf("renamed revision = %d, want 2", renamed.Revision)
	}
	if _, err := env.tagService.Rename(ctx, env.principal, a.ID, a.Revision, "Stale Rename"); !errors.Is(err, platform.ErrRevisionConflict) {
		t.Fatalf("stale Rename() error = %v, want ErrRevisionConflict", err)
	}
	if got := env.tagsByKey()["revision a2"]; got.Name != "Revision A2" || got.Revision != 2 {
		t.Fatalf("tag after stale rename = %+v", got)
	}

	staleTarget := c.Revision.Next()
	if _, err := env.tagService.Merge(ctx, env.principal, todo.MergeInput{
		SourceIDs: []platform.ID{b.ID},
		SourceExpectedRevisions: map[platform.ID]platform.Revision{
			b.ID: b.Revision,
		},
		TargetID:               &c.ID,
		TargetExpectedRevision: &staleTarget,
	}); !errors.Is(err, platform.ErrRevisionConflict) {
		t.Fatalf("merge with stale target revision error = %v, want ErrRevisionConflict", err)
	}
	if tags := env.tagsByKey(); tags["revision b"].ID != b.ID || tags["revision c"].Revision != 1 {
		t.Fatalf("tags changed after stale target merge: %+v", tags)
	}

	staleSource := b.Revision.Next()
	if _, err := env.tagService.Merge(ctx, env.principal, todo.MergeInput{
		SourceIDs: []platform.ID{b.ID},
		SourceExpectedRevisions: map[platform.ID]platform.Revision{
			b.ID: staleSource,
		},
		TargetID:               &c.ID,
		TargetExpectedRevision: &c.Revision,
	}); !errors.Is(err, platform.ErrRevisionConflict) {
		t.Fatalf("merge with stale source revision error = %v, want ErrRevisionConflict", err)
	}
	if tags := env.tagsByKey(); tags["revision b"].ID != b.ID || tags["revision c"].Revision != 1 {
		t.Fatalf("tags changed after stale source merge: %+v", tags)
	}

	merged, err := env.tagService.Merge(ctx, env.principal, todo.MergeInput{
		SourceIDs: []platform.ID{b.ID},
		SourceExpectedRevisions: map[platform.ID]platform.Revision{
			b.ID: b.Revision,
		},
		TargetID:               &c.ID,
		TargetExpectedRevision: &c.Revision,
	})
	if err != nil {
		t.Fatalf("Merge() error = %v", err)
	}
	if merged.Target.Revision != 2 {
		t.Fatalf("merged target revision = %d, want 2", merged.Target.Revision)
	}

	if err := env.tagService.Delete(ctx, env.principal, c.ID, c.Revision); !errors.Is(err, platform.ErrRevisionConflict) {
		t.Fatalf("stale Delete() error = %v, want ErrRevisionConflict", err)
	}
	if got := env.tagsByKey()["revision c"]; got.Revision != 2 {
		t.Fatalf("tag after stale delete = %+v", got)
	}
	if err := env.tagService.Delete(ctx, env.principal, c.ID, merged.Target.Revision); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, exists := env.tagsByKey()["revision c"]; exists {
		t.Fatal("tag remained after current-revision delete")
	}
}

func TestTagMergeMigratesAssociationsAndRefreshesFTS(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	createQuick := func(text string) todo.Todo {
		t.Helper()
		item, err := env.todoService.QuickCreate(ctx, env.principal, text)
		if err != nil {
			t.Fatalf("QuickCreate(%q) error = %v", text, err)
		}
		return item
	}
	t1 := createQuick("T1 #Alpha #Target")
	t2 := createQuick("T2 #Alpha")
	t3 := createQuick("T3 #Beta")
	_ = createQuick("T4 #Target")
	t5 := createQuick("T5 #Gamma")

	tags := env.tagsByKey()
	alpha := tags["alpha"]
	beta := tags["beta"]
	target := tags["target"]
	gamma := tags["gamma"]
	if alpha.ID == "" || beta.ID == "" || target.ID == "" || gamma.ID == "" {
		t.Fatalf("initial tags = %+v", tags)
	}

	merged, err := env.tagService.Merge(ctx, env.principal, todo.MergeInput{
		SourceIDs: []platform.ID{alpha.ID, beta.ID},
		SourceExpectedRevisions: map[platform.ID]platform.Revision{
			alpha.ID: alpha.Revision,
			beta.ID:  beta.Revision,
		},
		TargetID:               &target.ID,
		TargetExpectedRevision: &target.Revision,
	})
	if err != nil {
		t.Fatalf("Merge() error = %v", err)
	}
	if merged.Target.ID != target.ID || merged.Target.Revision != 2 || len(merged.MergedSourceIDs) != 2 || len(merged.AffectedTodoIDs) != 3 {
		t.Fatalf("merge result = %+v", merged)
	}
	affected := map[platform.ID]bool{}
	for _, id := range merged.AffectedTodoIDs {
		affected[id] = true
	}
	for _, id := range []platform.ID{t1.ID, t2.ID, t3.ID} {
		if !affected[id] {
			t.Fatalf("affected Todo set missing %s: %+v", id, merged.AffectedTodoIDs)
		}
	}

	tags = env.tagsByKey()
	if _, exists := tags["alpha"]; exists {
		t.Fatal("source tag alpha still exists after merge")
	}
	if _, exists := tags["beta"]; exists {
		t.Fatal("source tag beta still exists after merge")
	}
	for _, item := range []todo.Todo{t1, t2, t3} {
		reloaded, err := env.todoService.Get(ctx, env.principal, item.ID)
		if err != nil {
			t.Fatalf("Get() after merge error = %v", err)
		}
		if len(reloaded.Tags) != 1 || reloaded.Tags[0].ID != target.ID {
			t.Fatalf("merged Todo %s tags = %+v", reloaded.Title, reloaded.Tags)
		}
	}
	if titles := env.titlesForQuery("alpha"); len(titles) != 0 {
		t.Fatalf("alpha still searchable: %#v", titles)
	}
	if titles := env.titlesForQuery("beta"); len(titles) != 0 {
		t.Fatalf("beta still searchable: %#v", titles)
	}
	if got := titleSet(env.page(todo.ListInput{Query: "target", Limit: 50}).Items); !got["T1"] || !got["T2"] || !got["T3"] || !got["T4"] {
		t.Fatalf("target search = %#v", got)
	}

	mergeEvents := env.events(env.principal.WorkspaceID(), outbox.TopicTagMerged)
	if len(mergeEvents) != 1 {
		t.Fatalf("tag.merged events = %d, want 1", len(mergeEvents))
	}
	var mergePayload outbox.TagMergePayload
	if err := json.Unmarshal(mergeEvents[0].Payload, &mergePayload); err != nil {
		t.Fatalf("decode tag.merged payload: %v", err)
	}
	if mergePayload.TargetTagID != target.ID.String() || len(mergePayload.SourceTagIDs) != 2 || len(mergePayload.AffectedTodoIDs) != 3 {
		t.Fatalf("tag.merged payload = %+v", mergePayload)
	}

	consolidatedName := "Consolidated"
	createdBefore := len(env.events(env.principal.WorkspaceID(), outbox.TopicTagCreated))
	mergedByName, err := env.tagService.Merge(ctx, env.principal, todo.MergeInput{
		SourceIDs: []platform.ID{gamma.ID},
		SourceExpectedRevisions: map[platform.ID]platform.Revision{
			gamma.ID: gamma.Revision,
		},
		TargetName: &consolidatedName,
	})
	if err != nil {
		t.Fatalf("Merge(by name) error = %v", err)
	}
	if mergedByName.Target.NormalizedKey != "consolidated" || mergedByName.Target.Revision != 1 {
		t.Fatalf("merge target = %+v", mergedByName.Target)
	}
	if len(env.events(env.principal.WorkspaceID(), outbox.TopicTagCreated)) != createdBefore+1 {
		t.Fatal("merge by name did not emit target tag.created event")
	}
	reloadedT5, err := env.todoService.Get(ctx, env.principal, t5.ID)
	if err != nil {
		t.Fatalf("Get(T5) error = %v", err)
	}
	if len(reloadedT5.Tags) != 1 || reloadedT5.Tags[0].ID != mergedByName.Target.ID {
		t.Fatalf("T5 tags after merge by name = %+v", reloadedT5.Tags)
	}
	if titles := env.titlesForQuery("gamma"); len(titles) != 0 {
		t.Fatalf("gamma still searchable: %#v", titles)
	}
	if titles := env.titlesForQuery("consolidated"); len(titles) != 1 || titles[0] != "T5" {
		t.Fatalf("consolidated search = %#v", titles)
	}

	if _, err := env.tagService.Merge(ctx, env.principal, todo.MergeInput{
		SourceIDs: []platform.ID{merged.Target.ID},
		SourceExpectedRevisions: map[platform.ID]platform.Revision{
			merged.Target.ID: merged.Target.Revision,
		},
		TargetID:               &merged.Target.ID,
		TargetExpectedRevision: &merged.Target.Revision,
	}); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("Merge(target as source) error = %v, want validation error", err)
	}
	if _, err := env.tagService.Merge(ctx, env.principal, todo.MergeInput{}); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("Merge(empty sources) error = %v, want validation error", err)
	}

	atomicTag, err := env.tagService.Ensure(ctx, env.principal, []string{"AtomicKeep"})
	if err != nil || len(atomicTag) != 1 {
		t.Fatalf("Ensure(AtomicKeep) = %+v, err = %v", atomicTag, err)
	}
	if _, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Atomic merge Todo",
		TagNames: []string{"AtomicKeep"},
	}); err != nil {
		t.Fatalf("Create(Atomic merge Todo) error = %v", err)
	}
	missingID := env.mustID()
	if _, err := env.tagService.Merge(ctx, env.principal, todo.MergeInput{
		SourceIDs: []platform.ID{atomicTag[0].ID, missingID},
		SourceExpectedRevisions: map[platform.ID]platform.Revision{
			atomicTag[0].ID: 1,
			missingID:       1,
		},
		TargetID:               &mergedByName.Target.ID,
		TargetExpectedRevision: &mergedByName.Target.Revision,
	}); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("Merge(with missing source) error = %v, want ErrNotFound", err)
	}
	afterFailedMerge := env.tagsByKey()
	if _, exists := afterFailedMerge["atomickeep"]; !exists {
		t.Fatal("failed merge deleted a valid source tag")
	}
}

func TestTagDeleteAndTodoTagReplacement(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	item, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Tagged",
		TagNames: []string{"One", "Two"},
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	tags := env.tagsByKey()
	one := tags["one"]
	two := tags["two"]
	if one.ID == "" || two.ID == "" {
		t.Fatalf("tags = %+v", tags)
	}

	replaced, err := env.todoService.ReplaceTags(ctx, env.principal, item.ID, 1, []platform.ID{two.ID})
	if err != nil {
		t.Fatalf("ReplaceTags() error = %v", err)
	}
	if replaced.Revision != 2 || len(replaced.Tags) != 1 || replaced.Tags[0].ID != two.ID {
		t.Fatalf("replaced Todo = %+v", replaced)
	}
	activities := env.activities(item.ID)
	if activities[len(activities)-1].Kind != todo.ActivityTagsChanged {
		t.Fatalf("last activity = %+v, want tags_changed", activities[len(activities)-1])
	}
	replaceEvents := env.events(env.principal.WorkspaceID(), outbox.TopicTodoTagsReplaced)
	if len(replaceEvents) != 1 {
		t.Fatalf("todo.tags-replaced events = %d, want 1", len(replaceEvents))
	}
	var replacePayload outbox.TodoTagsPayload
	if err := json.Unmarshal(replaceEvents[0].Payload, &replacePayload); err != nil {
		t.Fatalf("decode todo.tags-replaced payload: %v", err)
	}
	if replacePayload.Revision != 2 || len(replacePayload.TagIDs) != 1 || replacePayload.TagIDs[0] != two.ID.String() {
		t.Fatalf("todo.tags-replaced payload = %+v", replacePayload)
	}
	if titles := env.titlesForQuery("one"); len(titles) != 0 {
		t.Fatalf("removed tag still searchable: %#v", titles)
	}
	if titles := env.titlesForQuery("two"); len(titles) != 1 || titles[0] != "Tagged" {
		t.Fatalf("retained tag search = %#v", titles)
	}

	other := env.newOtherPrincipal("foreign")
	foreignTags, err := env.tagService.Ensure(ctx, other, []string{"Foreign"})
	if err != nil || len(foreignTags) != 1 {
		t.Fatalf("foreign Ensure() = %+v, err = %v", foreignTags, err)
	}
	if _, err := env.todoService.ReplaceTags(ctx, env.principal, item.ID, 2, []platform.ID{foreignTags[0].ID}); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("foreign tag ReplaceTags() error = %v, want ErrNotFound", err)
	}
	unchanged, err := env.todoService.Get(ctx, env.principal, item.ID)
	if err != nil || unchanged.Revision != 2 {
		t.Fatalf("Todo changed after foreign tag rejection: %+v, err = %v", unchanged, err)
	}

	three, err := env.tagService.Ensure(ctx, env.principal, []string{"Three"})
	if err != nil || len(three) != 1 {
		t.Fatalf("Ensure(Three) = %+v, err = %v", three, err)
	}
	env.clock.Advance(time.Second)
	replacedWithThree, err := env.todoService.ReplaceTags(ctx, env.principal, item.ID, 2, []platform.ID{three[0].ID})
	if err != nil {
		t.Fatalf("ReplaceTags(Three) error = %v", err)
	}
	if replacedWithThree.Revision != 3 || len(replacedWithThree.Tags) != 1 || replacedWithThree.Tags[0].ID != three[0].ID {
		t.Fatalf("Todo after replacing with Three = %+v", replacedWithThree)
	}
	if titles := env.titlesForQuery("two"); len(titles) != 0 {
		t.Fatalf("old tag still in FTS after replacement: %#v", titles)
	}
	if titles := env.titlesForQuery("three"); len(titles) != 1 {
		t.Fatalf("new tag missing from FTS: %#v", titles)
	}
	if got := len(env.events(env.principal.WorkspaceID(), outbox.TopicTodoUpdated)); got != 0 {
		t.Fatalf("todo.replace_tags emitted %d todo.updated events, want 0", got)
	}

	env.clock.Advance(time.Second)
	if err := env.tagService.Delete(ctx, env.principal, three[0].ID, three[0].Revision); err != nil {
		t.Fatalf("Delete(tag) error = %v", err)
	}
	afterTagDelete, err := env.todoService.Get(ctx, env.principal, item.ID)
	if err != nil {
		t.Fatalf("Get() after tag delete error = %v", err)
	}
	if afterTagDelete.Revision != 3 || len(afterTagDelete.Tags) != 0 {
		t.Fatalf("Todo after tag delete = %+v", afterTagDelete)
	}
	if titles := env.titlesForQuery("three"); len(titles) != 0 {
		t.Fatalf("deleted tag still searchable: %#v", titles)
	}
	deletedEvents := env.events(env.principal.WorkspaceID(), outbox.TopicTagDeleted)
	if len(deletedEvents) != 1 {
		t.Fatalf("tag.deleted events = %d, want 1", len(deletedEvents))
	}
	var deletedPayload outbox.TagEventPayload
	if err := json.Unmarshal(deletedEvents[0].Payload, &deletedPayload); err != nil {
		t.Fatalf("decode tag.deleted payload: %v", err)
	}
	if deletedPayload.TagID != three[0].ID.String() || deletedPayload.Name != "Three" {
		t.Fatalf("tag.deleted payload = %+v", deletedPayload)
	}
	if len(deletedPayload.AffectedTodoIDs) != 1 || deletedPayload.AffectedTodoIDs[0] != item.ID.String() {
		t.Fatalf("tag.deleted affected Todos = %v, want %s", deletedPayload.AffectedTodoIDs, item.ID)
	}
}

func TestCategoryTagsShareColorAndColorUpdatesPropagate(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	ensured, err := env.tagService.Ensure(ctx, env.principal, []string{"里程碑::v48", "里程碑::v49", "flanker"})
	if err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	if len(ensured) != 3 {
		t.Fatalf("Ensure() tags = %+v, want 3", ensured)
	}
	byName := map[string]todo.Tag{}
	for _, tag := range ensured {
		byName[tag.Name] = tag
		if _, err := todo.NormalizeTagColor(tag.Color); err != nil {
			t.Fatalf("tag %s color = %q: %v", tag.Name, tag.Color, err)
		}
	}
	v48 := byName["里程碑::v48"]
	v49 := byName["里程碑::v49"]
	if v48.CategoryName != "里程碑" || v48.CategoryKey != "里程碑" || v48.Color != v49.Color {
		t.Fatalf("category tags did not share color: v48=%+v v49=%+v", v48, v49)
	}
	single := byName["flanker"]
	originalSingleColor := single.Color

	env.clock.Advance(time.Second)
	updated, err := env.tagService.SetColor(ctx, env.principal, v48.ID, v48.Revision, "#123456")
	if err != nil {
		t.Fatalf("SetColor() error = %v", err)
	}
	if updated.Color != "#123456" {
		t.Fatalf("updated color = %q, want #123456", updated.Color)
	}
	tags := env.tagsByKey()
	groupV48 := tags["里程碑::v48"]
	groupV49 := tags["里程碑::v49"]
	if groupV48.Color != "#123456" || groupV49.Color != "#123456" {
		t.Fatalf("category color propagation = v48:%+v v49:%+v", groupV48, groupV49)
	}
	if groupV49.Revision <= v49.Revision {
		t.Fatalf("sibling revision did not advance: before=%d after=%d", v49.Revision, groupV49.Revision)
	}
	if tags["flanker"].Color != originalSingleColor {
		t.Fatalf("single tag color changed: before=%s after=%s", originalSingleColor, tags["flanker"].Color)
	}
	if len(env.events(env.principal.WorkspaceID(), outbox.TopicTagColorUpdated)) != 1 {
		t.Fatal("category color update did not emit tag.color-updated")
	}
}
