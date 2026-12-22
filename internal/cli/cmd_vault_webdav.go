package cli

import (
	"context"
	"fmt"
	"github.com/OpenTodoApp/opentodo/internal/vault"
	"os"
	"strconv"
	"strings"
)

func vaultWebDAV(a *App, ctx context.Context, g *globalFlags, args []string) error {
	set := a.flagSet("vault webdav", g)
	dir := set.String("data-dir", "/data/bridge", "private persistent state directory")
	limit := set.Int("max-deletes", 5, "maximum deletions per sync")
	pos, err := parseArgs(set, "vault webdav", args)
	if err != nil {
		return a.helpOr("vault", err)
	}
	if envTrue(a.Getenv("OPENTODO_READ_ONLY")) {
		g.readOnly = true
	}
	if len(pos) != 0 {
		return usageErr("ot vault webdav does not accept positional arguments")
	}
	if envTrue(a.Getenv("TASKNOTES_DRY_RUN")) {
		g.dryRun = true
	}
	if raw := a.Getenv("TASKNOTES_MAX_DELETES"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return usageErr("invalid TASKNOTES_MAX_DELETES")
		}
		*limit = n
	}
	if *limit < 0 {
		return usageErr("max-deletes must be nonnegative")
	}
	password := a.Getenv("WEBDAV_PASSWORD")
	if file := a.Getenv("WEBDAV_PASSWORD_FILE"); file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		password = strings.TrimRight(string(b), "\r\n")
	}
	s, err := a.vaultConnect(ctx, g, *dir)
	if err != nil {
		return err
	}
	s.opts.MaxDeletes = *limit
	s.opts.TaskNotesImportOrphans = envTrue(a.Getenv("TASKNOTES_IMPORT_ORPHANS"))
	s.opts.ObsidianVaultName = a.Getenv("OBSIDIAN_VAULT_NAME")
	rep, err := vault.SyncDAV(ctx, vault.DAVOptions{
		DAV:     vault.DAV{Root: a.Getenv("WEBDAV_TASKS_URL"), SettingsURL: a.Getenv("WEBDAV_SETTINGS_URL"), ArchiveURL: a.Getenv("WEBDAV_ARCHIVE_URL"), Username: a.Getenv("WEBDAV_USERNAME"), Password: password},
		DataDir: *dir, Profile: s.target.Profile, Server: s.target.URL, UserID: s.opts.UserID, Sync: s.opts,
	})
	if err != nil {
		return vaultErr(*dir, err)
	}
	if g.json {
		return a.printJSON(rep)
	}
	// Avoid disclosing task contents in normal background logs.
	if g.dryRun {
		a.printVaultReport(rep)
	} else {
		fmt.Fprintf(a.Stdout, "TaskNotes: %d tasks; %d created, %d updated, %d trashed, %d writes, %d conflicts, %d warnings; cursor %d\n", rep.Tasks, rep.Created, rep.Updated, rep.Trashed, rep.Written, rep.Conflicts, len(rep.Warnings), rep.Cursor)
	}
	return nil
}
