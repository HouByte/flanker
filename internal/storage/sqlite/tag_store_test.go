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
	if len(ensured) != 1 || ensured[0].Name != "Work" || ensured[0].NormalizedKey != "work" {
		t.Fatalf("ensured tags = %+v", ensured)
	}
	again, err := env.tagService.Ensure(ctx, env.principal, []string{"WORK"})
	if err != nil {
		t.Fatalf("second Ensure() error = %v", err)
	}
	if len(again) != 1 || again[0].ID != ensured[0].ID {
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
	if len(item.Tags) != 1 || item.Tags[0].ID != ensured[0].ID {
		t.Fatalf("Todo tags = %+v", item.Tags)
	}
	if titles := env.titlesForQuery("work"); len(titles) != 1 || titles[0] != "Tracked task" {
		t.Fatalf("search work = %#v", titles)
	}

	env.clock.Advance(2 * time.Second)
	renamed, err := env.tagService.Rename(ctx, env.principal, ensured[0].ID, " project   漢字 ")
	if err != nil {
		t.Fatalf("Rename() error = %v", err)
	}
	if renamed.Name != "project 漢字" || renamed.NormalizedKey != "project 漢字" {
		t.Fatalf("renamed tag = %+v", renamed)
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
	if _, err := env.tagService.Rename(ctx, env.principal, renamed.ID, "OTHER"); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("conflicting Rename() error = %v, want ErrConflict", err)
	}
	tags := env.tagsByKey()
	if _, ok := tags["project 漢字"]; !ok {
		t.Fatalf("conflicting rename changed tag state: %+v", tags)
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
		TargetID:  &target.ID,
	})
	if err != nil {
		t.Fatalf("Merge() error = %v", err)
	}
	if merged.Target.ID != target.ID || len(merged.MergedSourceIDs) != 2 || len(merged.AffectedTodoIDs) != 3 {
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
		SourceIDs:  []platform.ID{gamma.ID},
		TargetName: &consolidatedName,
	})
	if err != nil {
		t.Fatalf("Merge(by name) error = %v", err)
	}
	if mergedByName.Target.NormalizedKey != "consolidated" {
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
		SourceIDs: []platform.ID{target.ID},
		TargetID:  &target.ID,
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
		TargetID:  &mergedByName.Target.ID,
	}); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("Merge(with missing source) error = %v, want ErrNotFound", err)
	}
	afterFailedMerge := env.tagsByKey()
	if _, exists := afterFailedMerge["atomickeep"]; !exists {
		t.Fatal("failed merge deleted a valid source tag")
	}
}

func TestTagDeleteReplaceAndDirectTagStoreReplacement(t *testing.T) {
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
	now := platform.NormalizeTime(env.clock.Now())
	directUpdated := unchanged
	directUpdated.Revision = 3
	directUpdated.UpdatedAt = now
	activityID := env.mustID()
	eventID := env.mustID()
	workspaceID := env.principal.WorkspaceID()
	event, err := outbox.NewEvent(
		eventID,
		&workspaceID,
		outbox.TopicTodoTagsReplaced,
		outbox.AggregateTodo,
		item.ID.String(),
		outbox.TodoTagsPayload{
			WorkspaceID: workspaceID.String(),
			TodoID:      item.ID.String(),
			Revision:    3,
			TagIDs:      []string{three[0].ID.String()},
			ActorType:   string(env.principal.Actor.Type),
			ActorID:     env.principal.Actor.ID,
		},
		now,
	)
	if err != nil {
		t.Fatalf("NewEvent() error = %v", err)
	}
	direct, err := env.tags.ReplaceTodoTags(ctx, todo.ReplaceTodoTagsParams{
		WorkspaceID:      workspaceID,
		TodoID:           item.ID,
		ExpectedRevision: 2,
		Todo:             directUpdated,
		Activity: todo.Activity{
			ID:          activityID,
			WorkspaceID: workspaceID,
			TodoID:      item.ID,
			Kind:        todo.ActivityTagsChanged,
			Actor:       env.principal.Actor,
			CreatedAt:   now,
		},
		Event:  event,
		TagIDs: []platform.ID{three[0].ID},
		Now:    now,
	})
	if err != nil {
		t.Fatalf("TagStore.ReplaceTodoTags() error = %v", err)
	}
	if direct.Revision != 3 || len(direct.Tags) != 1 || direct.Tags[0].ID != three[0].ID {
		t.Fatalf("direct tag replacement = %+v", direct)
	}
	if titles := env.titlesForQuery("two"); len(titles) != 0 {
		t.Fatalf("old tag still in FTS after direct replacement: %#v", titles)
	}
	if titles := env.titlesForQuery("three"); len(titles) != 1 {
		t.Fatalf("new tag missing from FTS: %#v", titles)
	}

	env.clock.Advance(time.Second)
	if err := env.tagService.Delete(ctx, env.principal, three[0].ID); err != nil {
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
