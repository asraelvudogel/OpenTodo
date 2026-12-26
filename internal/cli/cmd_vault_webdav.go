package cli

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/OpenTodoApp/opentodo/internal/vault"
)

func vaultWebDAV(a *App, ctx context.Context, g *globalFlags, args []string) error {
	set := a.flagSet("vault webdav", g)
	dir := set.String("data-dir", "/data/bridge", "private persistent state directory")
	limit := set.Int("max-deletes", 5, "maximum deletions per sync")
	check := set.Bool("compatibility-check", false, "check the server sync contract without task or WebDAV writes")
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
	s, err := a.vaultConnect(ctx, g, *dir)
	if err != nil {
		return err
	}
	// Every WebDAV exchange rejects incomplete or incompatible replies instead
	// of accepting Go's implicit zero values as real server data.
	transport := s.opts.Transport.(*vault.HTTPTransport)
	transport.BridgeContract = true
	if *check {
		if s.opts.UserID == "" {
			return fmt.Errorf("incompatible OpenTodo account response: missing user ID")
		}
		if err := transport.ProbeBridge(ctx); err != nil {
			return vaultErr(*dir, err)
		}
		// A distinctive success marker, not a real sync report.
		if g.json {
			return a.printJSON(struct {
				Compatibility int `json:"compatibility"`
				vault.Report
			}{Compatibility: 1, Report: vault.Report{Warnings: []string{}, Events: []vault.Event{}}})
		}
		fmt.Fprintln(a.Stdout, "TaskNotes API compatibility check passed")
		return nil
	}
	password := a.Getenv("WEBDAV_PASSWORD")
	if file := a.Getenv("WEBDAV_PASSWORD_FILE"); file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		password = strings.TrimRight(string(b), "\r\n")
	}
	policy := &vault.ArchivePolicy{WarnCount: 10, WarnPercent: 20, MaxCount: 100, MaxPercent: 80}
	for _, item := range []struct {
		key   string
		value *int
	}{{"ARCHIVE_WARN_COUNT", &policy.WarnCount}, {"ARCHIVE_WARN_PERCENT", &policy.WarnPercent}, {"ARCHIVE_MAX_COUNT", &policy.MaxCount}, {"ARCHIVE_MAX_PERCENT", &policy.MaxPercent}} {
		if raw := a.Getenv(item.key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				return usageErr("invalid %s", item.key)
			}
			*item.value = n
		}
	}
	if err := policy.Validate(); err != nil {
		return usageErr("%s", err.Error())
	}
	s.opts.ArchivePolicy = policy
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
