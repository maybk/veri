package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"veri/clikit/i18n"
	"veri/clikit/term"
	"veri/internal/app"
	"veri/internal/render"
	"veri/internal/spec"
)

type providersJSONOutput struct {
	Providers []app.ProviderStatus `json:"providers"`
}

// newProvidersCmd 构建 `veri providers` 子命令，展示全部内置 Provider 的运行期状态表或 JSON 输出。
func newProvidersCmd(rt *runtimeEnv) *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:     "providers",
		GroupID: groupAdmin,
		Short:   rt.cat.T("providers.short"),
		Args:    requireNoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			application, err := rt.loadApp()
			if err != nil {
				return err
			}
			statuses := application.ProviderStatuses()
			if jsonOut {
				if statuses == nil {
					statuses = []app.ProviderStatus{}
				}
				text, jErr := render.MarshalEnvelopeJSON(providersJSONOutput{Providers: statuses})
				if jErr != nil {
					return jErr
				}
				_, _ = fmt.Fprint(rt.stdout, text)
				return nil
			}
			printProviderTable(rt, statuses)
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, rt.cat.T("providers.flag.json"))
	return cmd
}

// printProviderTable 以彩色对齐表格输出 Provider 状态（供 `veri providers` 与 `veri doctor` 共用）。
func printProviderTable(rt *runtimeEnv, statuses []app.ProviderStatus) {
	pal := term.DetectPalette(rt.stdout, rt.flags.noColor, rt.getenv)
	cat := rt.cat
	headers := []string{
		cat.T("table.providers.name"),
		cat.T("table.providers.role"),
		cat.T("table.providers.status"),
		cat.T("table.providers.source"),
		cat.T("table.providers.endpoint"),
		cat.T("table.providers.timeout"),
		cat.T("table.providers.details"),
	}
	enabledLabel := cat.T("table.val.enabled")
	disabledLabel := cat.T("table.val.disabled")
	missingLabel := cat.T("table.val.missing")
	disabledConfigLabel := cat.T("providers.detail.disabled_config")

	rows := make([][]string, 0, len(statuses))
	for _, s := range statuses {
		statusText := disabledLabel
		if s.Enabled {
			statusText = enabledLabel
		}
		sourceText := formatProviderSource(cat, s.Source)
		timeoutText := s.Timeout
		if timeoutText == "" {
			timeoutText = "-"
		}
		detailText := s.Details
		if !s.Enabled {
			if s.Details == spec.DetailDisabledInConfig {
				detailText = disabledConfigLabel
			} else if info, ok := spec.LookupProvider(s.Name); ok && info.NeedsCredential() {
				detailText = cat.T("providers.detail.need_key", "provider", info.CredentialOwner(), "env", info.EnvVars[0])
			}
		}
		rows = append(rows, []string{s.Name, s.Role, statusText, sourceText, s.Endpoint, timeoutText, detailText})
	}
	term.WriteTable(rt.stdout, headers, rows, term.TableStyle{
		Header: pal.Bold,
		Cell: func(col int, val string) string {
			switch col {
			case 2:
				if val == enabledLabel {
					return pal.Green(val)
				}
				return pal.Dim(val)
			case 3:
				if val == missingLabel || val == "-" {
					return pal.Dim(val)
				}
			case 4, 5:
				if val == "-" {
					return pal.Dim(val)
				}
			case 6:
				if val == disabledConfigLabel {
					return pal.Dim(val)
				}
			}
			return val
		},
	})
}

func formatProviderSource(cat i18n.Catalog, raw string) string {
	s := strings.TrimSpace(raw)
	switch s {
	case "", "-":
		return "-"
	case spec.CredSourceMissing:
		return cat.T("table.val.missing")
	case spec.CredSourceOptional:
		return cat.T("table.val.optional")
	}
	parts := strings.Split(s, "+")
	labels := make([]string, 0, len(parts))
	for _, part := range parts {
		label := mapProviderSourcePart(cat, strings.TrimSpace(part))
		if label != "" && !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	if len(labels) == 0 {
		return "-"
	}
	return strings.Join(labels, "+")
}

func mapProviderSourcePart(cat i18n.Catalog, part string) string {
	switch {
	case part == "":
		return ""
	case part == spec.SecretsFileName:
		return cat.T("table.val.source_vault")
	case part == spec.ConfigFileName:
		return cat.T("table.val.source_config")
	case strings.HasPrefix(part, spec.CredSourceEnvPrefix):
		return cat.T("table.val.source_env")
	default:
		return part
	}
}
