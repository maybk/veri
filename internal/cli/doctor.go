package cli

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"veri/clikit"
	"veri/clikit/term"
	"veri/internal/app"
	"veri/internal/config"
	"veri/internal/core"
	"veri/internal/render"
	"veri/internal/spec"
)

// newDoctorCmd 构建 `veri doctor` 子命令，输出运行环境、配置权限、路由链与可选 `--live` 连通性诊断报告。
func newDoctorCmd(rt *runtimeEnv) *cobra.Command {
	var live bool
	var yes bool
	var jsonOut bool

	cmd := &cobra.Command{
		Use:     "doctor",
		GroupID: groupAdmin,
		Short:   rt.cat.T("doctor.short"),
		Example: rt.cat.T("doctor.example"),
		Args:    requireNoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			application, err := rt.loadAppSilent()
			if err != nil {
				return err
			}
			if live && !yes {
				proceed, cErr := confirmDoctorLive(cmd.Context(), rt)
				if cErr != nil || !proceed {
					return cErr
				}
			}

			rep := application.RunDoctor(cmd.Context(), string(rt.uiLocale), rt.uiSource, live)
			exitErr := doctorExitError(rep)
			if jsonOut {
				text, jErr := render.MarshalEnvelopeJSON(rep)
				if jErr != nil {
					return jErr
				}
				_, _ = fmt.Fprint(rt.stdout, text)
				return exitErr
			}

			printDoctorReport(rt, rep)
			if rep.Issues == 0 {
				return nil
			}
			return exitErr
		},
	}

	cmd.Flags().BoolVar(&live, "live", false, rt.cat.T("doctor.flag.live"))
	cmd.Flags().BoolVar(&yes, "yes", false, rt.cat.T("doctor.flag.yes"))
	cmd.Flags().BoolVar(&jsonOut, "json", false, rt.cat.T("doctor.flag.json"))
	return cmd
}

func confirmDoctorLive(ctx context.Context, rt *runtimeEnv) (bool, error) {
	confirmed, err := term.Confirm(ctx, rt.stdin, rt.stderr, rt.cat.T("doctor.confirm_live"))
	if err != nil {
		if isInputInterrupted(err) {
			return false, handledExitError{code: clikit.ExitInterrupted}
		}
		return false, core.NewError(core.CodeInvalidArgument, "doctor --live requires --yes when running non-interactively").
			WithHint("Pass `--yes` to confirm live requests: `veri doctor --live --yes`.").
			WithI18n("err.doctor_live_noninteractive", "hint.doctor_live_noninteractive")
	}
	if !confirmed {
		_, _ = fmt.Fprintln(rt.stderr, rt.cat.T("doctor.aborted"))
		return false, nil
	}
	return true, nil
}

func printDoctorReport(rt *runtimeEnv, rep app.DoctorReport) {
	pal := term.DetectPalette(rt.stdout, rt.flags.noColor, rt.getenv)
	printDoctorRuntime(rt, pal, rep)
	printDoctorWarnings(rt, pal, rep)
	printDoctorNetwork(rt, pal, rep)
	printDoctorChains(rt, pal, rep)

	_, _ = fmt.Fprintln(rt.stdout)
	printProviderTable(rt, rep.Providers)

	if len(rep.LiveChecks) > 0 {
		_, _ = fmt.Fprintln(rt.stdout)
		printDoctorLiveChecks(rt, pal, rep.LiveChecks)
	}

	_, _ = fmt.Fprintln(rt.stdout)
	printDoctorSummary(rt, pal, rep)
}

func printDoctorRuntime(rt *runtimeEnv, pal term.Palette, rep app.DoctorReport) {
	_, _ = fmt.Fprintln(rt.stdout, pal.Bold("# "+rt.cat.T("doctor.header")))
	_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.runtime",
		"goVersion", rep.GoVersion, "os", rep.OS, "arch", rep.Arch, "version", rep.Version))
	_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.ui_locale",
		"locale", rep.UILocale, "source", rep.UILocaleSource))

	if rep.ConfigExists {
		if rep.ConfigMode != "" {
			_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.config_found",
				"path", rep.ConfigPath, "mode", rep.ConfigMode))
		} else {
			_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.config_found_plain",
				"path", rep.ConfigPath))
		}
	} else {
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.config_missing",
			"path", rep.ConfigPath))
	}

	if rep.SecretsExists {
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.secrets_found",
			"path", rep.SecretsPath))
	} else {
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.secrets_missing",
			"path", rep.SecretsPath))
	}
}

func printDoctorWarnings(rt *runtimeEnv, pal term.Palette, rep app.DoctorReport) {
	if len(rep.UnknownKeys) > 0 {
		_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Yellow(rt.cat.T("doctor.unknown_config_keys_warn",
			"keys", strings.Join(rep.UnknownKeys, ", "))))
	}
	if rep.PermWarning {
		headersOnly := len(rep.PlaintextProviders) == 0 && len(rep.PlaintextHeaderKeys) > 0
		_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Yellow(formatDoctorPermWarn(rt.cat, rep.ConfigMode, rep.ConfigPath, headersOnly)))
	} else if len(rep.PlaintextProviders) > 0 {
		_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Yellow(rt.cat.T("doctor.plaintext_hint",
			"providers", strings.Join(rep.PlaintextProviders, ", "))))
	}
	if len(rep.PlaintextHeaderKeys) > 0 {
		_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Yellow(rt.cat.T("doctor.plaintext_headers_hint",
			"headers", strings.Join(rep.PlaintextHeaderKeys, ", "))))
	}
	if rep.VaultPermWarning {
		_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Yellow(formatVaultPermWarn(rt.cat)))
	}
	for _, issue := range rep.MissingHeaderRefs {
		if issue.Kind == config.HeaderRefKindVault {
			_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Yellow(rt.cat.T("doctor.missing_header_vault_warn",
				"key", issue.ConfigKey, "ref", issue.Ref)))
		} else {
			_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Yellow(rt.cat.T("doctor.missing_header_env_warn",
				"key", issue.ConfigKey, "env", issue.Target)))
		}
	}
	if rep.AllowPrivate {
		_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Yellow(rt.cat.T("doctor.private_warn")))
	}
	if rep.EnabledSearcher == 0 {
		switch {
		case rep.EnabledAnswerer == 0:
			_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Red(rt.cat.T("doctor.no_provider_err")))
		case !rep.AskCLIEnabled && !rep.AskMCPEnabled:
			_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Red(rt.cat.T("doctor.no_searcher_ask_disabled_err")))
		default:
			_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Yellow(rt.cat.T("doctor.no_searcher_ask_only_warn")))
		}
	}
}

func printDoctorNetwork(rt *runtimeEnv, pal term.Palette, rep app.DoctorReport) {
	switch {
	case rep.DNSError != "":
		_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Red(rt.cat.T("doctor.dns_fail",
			"host", rep.ProbeHost, "error", rep.DNSError)))
	case rep.FakeIPBlocked && rep.SuggestedFakeIPCIDR != "":
		_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Yellow(rt.cat.T("doctor.fake_ip_blocked",
			"host", rep.ProbeHost, "ip", rep.ProbeIP, "cidr", rep.SuggestedFakeIPCIDR)))
	case rep.FakeIPBlocked:
		_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Yellow(rt.cat.T("doctor.non_public_blocked",
			"host", rep.ProbeHost, "ip", rep.ProbeIP)))
	case len(rep.DetectedFakeIPCIDRs) > 0:
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.fake_ip_auto_detected",
			"host", rep.ProbeHost, "ip", rep.ProbeIP, "cidrs", strings.Join(rep.DetectedFakeIPCIDRs, ", ")))
	case rep.FakeIPDetected:
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.fake_ip_detected",
			"host", rep.ProbeHost, "ip", rep.ProbeIP))
	default:
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.dns_ok",
			"host", rep.ProbeHost, "ip", rep.ProbeIP))
	}
}

func printDoctorChains(rt *runtimeEnv, pal term.Palette, rep app.DoctorReport) {
	noneLabel := rt.cat.T("table.val.none")
	joinChain := func(items []string) string {
		if len(items) == 0 {
			return noneLabel
		}
		return strings.Join(items, " -> ")
	}

	searchLabel := joinChain(rep.SearchChain)
	if len(rep.SearchChainGlobal) > 0 {
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.search_chain_split", "strategy", rep.SearchStrategy, "chain", searchLabel))
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.search_chain_global", "chain", strings.Join(rep.SearchChainGlobal, " -> ")))
	} else {
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.search_chain", "strategy", rep.SearchStrategy, "chain", searchLabel))
	}

	fusionLabel := joinChain(rep.FusionChain)
	if len(rep.FusionChainGlobal) > 0 {
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.fusion_chain_split", "chain", fusionLabel))
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.fusion_chain_global", "chain", strings.Join(rep.FusionChainGlobal, " -> ")))
	} else if len(rep.FusionChain) > 0 {
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.fusion_chain", "chain", fusionLabel))
	}

	fetchLabel := joinChain(rep.FetchChain)
	if len(rep.FetchChainGlobal) > 0 {
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.fetch_chain_split", "strategy", rep.FetchStrategy, "chain", fetchLabel))
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.fetch_chain_global", "chain", strings.Join(rep.FetchChainGlobal, " -> ")))
	} else {
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.fetch_chain", "strategy", rep.FetchStrategy, "chain", fetchLabel))
	}

	askLabel := joinChain(rep.AskChain)
	cliAskState := formatDoctorToggleState(rt, rep.AskCLIEnabled)
	mcpAskState := formatDoctorToggleState(rt, rep.AskMCPEnabled)
	if len(rep.AskChainGlobal) > 0 {
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.ask_chain_split",
			"cli", cliAskState,
			"mcp", mcpAskState,
			"chain", askLabel))
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.ask_chain_global",
			"chain", strings.Join(rep.AskChainGlobal, " -> ")))
	} else {
		_, _ = fmt.Fprintln(rt.stdout, "- "+rt.cat.T("doctor.ask_chain",
			"cli", cliAskState,
			"mcp", mcpAskState,
			"chain", askLabel))
	}

	if rep.EnabledAnswerer > 0 {
		switch {
		case !rep.AskCLIEnabled && !rep.AskMCPEnabled && rep.EnabledSearcher > 0:
			_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Dim(rt.cat.T("doctor.ask_disabled_hint")))
		case rep.AskCLIEnabled && !rep.AskMCPEnabled:
			_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Dim(rt.cat.T("doctor.ask_mcp_disabled_hint")))
		case !rep.AskCLIEnabled && rep.AskMCPEnabled:
			_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Dim(rt.cat.T("doctor.ask_cli_disabled_hint")))
		}
	} else if rep.AskCLIEnabled || rep.AskMCPEnabled {
		if prov := firstOptInDisabledAnswerer(rep.Providers); prov != "" {
			_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Dim(rt.cat.T("doctor.ask_no_provider_opt_in_hint", "provider", prov)))
		} else {
			_, _ = fmt.Fprintln(rt.stdout, "- "+pal.Dim(rt.cat.T("doctor.ask_no_provider_hint")))
		}
	}
}

func formatDoctorToggleState(rt *runtimeEnv, on bool) string {
	if on {
		return rt.cat.T("table.val.on")
	}
	return rt.cat.T("table.val.off")
}

func printDoctorLiveChecks(rt *runtimeEnv, pal term.Palette, checks []app.LiveCheckResult) {
	liveHeaders := []string{
		rt.cat.T("table.live.provider"),
		rt.cat.T("table.live.status"),
		rt.cat.T("table.live.latency"),
		rt.cat.T("table.live.cost"),
		rt.cat.T("table.live.detail"),
	}
	liveRows := make([][]string, 0, len(checks))
	for _, lc := range checks {
		costLabel := lc.Cost
		if costLabel == "" {
			costLabel = "-"
		}
		provLabel := lc.Provider
		if lc.Kind == spec.KindFetch {
			provLabel += " (fetch)"
		}
		liveRows = append(liveRows, []string{
			provLabel,
			lc.Status,
			fmt.Sprintf("%dms", lc.LatencyMS),
			costLabel,
			lc.Error,
		})
	}
	term.WriteTable(rt.stdout, liveHeaders, liveRows, term.TableStyle{
		Header: pal.Bold,
		Cell: func(col int, val string) string {
			switch col {
			case 1:
				if val == "ok" {
					return pal.Green(val)
				}
				return pal.Red(val)
			case 3:
				if val == "-" {
					return pal.Dim(val)
				}
			}
			return val
		},
	})
}

func printDoctorSummary(rt *runtimeEnv, pal term.Palette, rep app.DoctorReport) {
	if rep.Issues == 0 {
		_, _ = fmt.Fprintln(rt.stdout, pal.Green(rt.cat.T("doctor.summary_ok",
			"enabled", strconv.Itoa(rep.EnabledSearcher),
			"fetchers", strconv.Itoa(rep.EnabledFetcher),
			"answerers", strconv.Itoa(rep.EnabledAnswerer))))
		return
	}
	_, _ = fmt.Fprintln(rt.stdout, pal.Yellow(rt.cat.T("doctor.summary_issues",
		"issues", strconv.Itoa(rep.Issues))))
}

func doctorExitError(rep app.DoctorReport) error {
	if rep.EnabledSearcher == 0 && (rep.EnabledAnswerer == 0 || (!rep.AskCLIEnabled && !rep.AskMCPEnabled)) {
		return handledExitError{code: clikit.ExitConfig}
	}
	for _, lc := range rep.LiveChecks {
		if lc.Status != "ok" {
			return handledExitError{code: clikit.ExitUnavailable}
		}
	}
	return nil
}

func firstOptInDisabledAnswerer(statuses []app.ProviderStatus) string {
	askRole := spec.RoleAsk.String()
	for _, st := range statuses {
		if !st.Enabled {
			continue
		}
		info, ok := spec.LookupProvider(st.Name)
		if !ok || !info.Roles.Has(spec.RoleAsk) {
			continue
		}
		if !slices.Contains(strings.Split(st.Role, ","), askRole) {
			return st.Name
		}
	}
	return ""
}
