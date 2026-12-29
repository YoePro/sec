//go:build linux

package governance

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMigrationUpdateProcessHelper(t *testing.T) {
	ledger := os.Getenv("SEC_MIGRATION_PROCESS_LEDGER")
	if ledger == "" {
		return
	}
	stop := strings.SplitN(os.Getenv("SEC_MIGRATION_PROCESS_STOP"), "|", 2)
	lease, stage, _ := stageMigrationFixture(t, ledger)
	defer lease.Close()
	stage.fault = func(event, file string) error {
		if len(stop) == 2 && event == stop[0] && file == stop[1] {
			fmt.Println("stopped")
			_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
			return errors.New("test must kill publisher")
		}
		return nil
	}
	_, err := stage.Publish(lockTestContext(t), PublishOptions{})
	t.Fatal("helper did not stop", err)
}

// Real process death at every source backup/install and durable commit exercises
// the shared journal's v1/v2 mixed intermediate states and exact restoration.
func TestMigrationUpdateProcessDeathRecovery(t *testing.T) {
	stops := []string{"after:commit|"}
	for _, name := range []string{"index.yaml", "core.yaml", "stdlib.yaml"} {
		for _, event := range []string{"after:backup", "after:install"} {
			stops = append(stops, event+"|governance/"+name)
		}
	}
	for _, stop := range stops {
		t.Run(stop, func(t *testing.T) {
			ledger := migrationReportDiskFixture(t)
			originals := map[string]string{}
			for _, name := range []string{"index.yaml", "core.yaml", "stdlib.yaml"} {
				originals[name] = readTestFile(t, filepath.Join(ledger, name))
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMigrationUpdateProcessHelper$")
			command.Env = append(os.Environ(), "SEC_MIGRATION_PROCESS_LEDGER="+ledger, "SEC_MIGRATION_PROCESS_STOP="+stop)
			command.Stderr = os.Stderr
			input, err := command.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			output, err := command.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := command.Start(); err != nil {
				t.Fatal(err)
			}
			defer command.Process.Kill()
			line, err := bufio.NewReader(output).ReadString('\n')
			if err != nil || line != "stopped\n" {
				t.Fatalf("helper failed before boundary: %q %v", line, err)
			}
			if err := command.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err := command.Wait(); err == nil {
				t.Fatal("publisher should be killed")
			}
			if reader, err := AcquireWorkspaceRead(lockTestContext(t), ledger); reader != nil || !errors.Is(err, ErrRecoveryRequired) {
				t.Fatal("reader admitted mixed/unrecovered state", err)
			}
			recovered, err := RecoverWorkspace(lockTestContext(t), ledger)
			committed := stop == "after:commit|"
			if err != nil || recovered.Committed != committed || recovered.RolledBack == committed {
				t.Fatal(recovered, err)
			}
			for name, original := range originals {
				current := readTestFile(t, filepath.Join(ledger, name))
				if !committed && current != original {
					t.Fatal("recovery lost original", name)
				}
				if committed && current == original {
					t.Fatal("committed output rolled back", name)
				}
			}
			preview, err := PreviewWorkspaceMigration(lockTestContext(t), ledger, "fixture")
			if err != nil || preview.Unchanged != committed {
				t.Fatal(preview, err)
			}
		})
	}
}
