// Package i18n holds every user-facing string in English, Russian and Dutch.
// Strings is a struct, not a map, so the compiler catches a missing
// translation and the test catches an empty one.
package i18n

import (
	"errors"
	"fmt"
	"slices"

	"github.com/aldeeyar/deez-review/internal/gitx"
	"github.com/aldeeyar/deez-review/internal/runner"
)

// Strings are the texts for one language. Fields ending in "F" are
// fmt format strings.
type Strings struct {
	// ReportLanguage is the language name used in the prompt to Claude.
	ReportLanguage string
	// YesKeys confirm a y/n question.
	YesKeys []string

	// List screen.
	ListTitle          string
	ListEmpty          string
	ListHelp           string
	ListAll            string
	ListDeleted        string
	ListDeleteErrF     string
	ListStopErrF       string
	ListReadErrF       string
	DeleteTitle        string
	DeleteRunningTitle string
	DeleteNote         string
	HelpDelete         string
	StatusRunning      string
	StatusDone         string
	StatusFailed       string
	AgoJustNow         string
	AgoMinutesF        string
	AgoHoursF          string
	AgoDaysF           string
	QuitPending        string
	QuitConfirm        string
	AnswerInterrupted  string

	// New review form.
	FormTitle         string
	FieldRepo         string
	FieldBranch       string
	FieldBase         string
	FieldModel        string
	FieldDesc         string
	PlaceholderRepo   string
	PlaceholderBranch string
	PlaceholderDesc   string
	ModelFromAgent    string
	ModelDefault      string
	FormBusy          string
	FormBusyPR        string
	HelpForm          string
	HelpFormBase      string
	HelpFormModel     string
	FieldAdvanced     string
	FieldReportLang   string
	HelpFormAdvanced  string
	HelpFormAgents    string
	HelpFormDesc      string

	// Settings screen.
	SettingsTitle      string
	FieldEngine        string
	FieldLanguage      string
	FieldAgents        string
	FieldStrategy      string
	StrategyMerge      string
	StrategyParallel   string
	StrategyOneAgent   string
	HelpSettingsAgents string
	AgentCodexNote     string
	HelpSettings       string
	AgentBuiltinLabel  string
	AgentAutoLabel     string
	AgentBundled       string
	AgentChooseHint    string
	AgentFilterHint    string
	AgentNoMatch       string
	HelpAgentPicker    string
	HelpAgentFilter    string
	CustomChoice       string
	HelpSettingsInput  string
	SettingsSavedF     string
	SettingsSaveErrF   string

	// Review screen.
	AskPlaceholder       string
	TaskHeading          string
	ReviewRunning        string
	ReviewFailed         string
	QuestionsHeading     string
	You                  string
	ErrorLabel           string
	HeaderModelF         string
	DateFormat           string
	Answering            string
	HelpDetail           string
	HelpDetailAsk        string
	FindingsTitle        string
	FindingsLoading      string
	FindingsEmpty        string
	HelpFindings         string
	HelpFindingCard      string
	SevCritical          string
	SevMajor             string
	SevMinor             string
	SevNit               string
	FindingWhere         string
	FindingProblem       string
	FindingFix           string
	FindingPrompt        string
	FindingAgentRunsF    string
	CopiedF              string
	CopyErrF             string
	FixTitleF            string
	FixBranchF           string
	FixSameBranchF       string
	FixDetached          string
	FixDirtyF            string
	HelpFixDirty         string
	HelpFixClean         string
	FixCommitPrompt      string
	HelpFixCommit        string
	FixStashMsgF         string
	AgentDoneF           string
	AgentStashedNote     string
	AgentErrF            string
	FixCommitErrF        string
	AgentStashedBackF    string
	FixChecking          string
	HelpFixCancel        string
	FixDivergedF         string
	FixClonedNote        string
	FixUntrackedF        string
	HelpFixDirtyDetached string
	HelpFixRetry         string
	HelpBack             string

	// Errors.
	ErrNoBranch       string
	ErrBranchMissingF string
	ErrNotDone        string
	ErrEmptyQuestion  string
	ErrPRRepoF        string
	ErrPRFetchF       string
	ErrPRCloneF       string
	PlaceholderRepoPR string

	// CLI.
	CLIStartingF string

	// doctor / first run.
	DoctorFirstRun       string
	ClaudeOKF            string
	ClaudeMissing        string
	CodexOKF             string
	CodexMissing         string
	GitOK                string
	GitMissing           string
	DirsOKF              string
	DirsErrF             string
	MigratedF            string
	MigrateSkippedF      string
	PressEnter           string
	ConfigCreatedF       string
	ConfigExistsF        string
	ConfigErrF           string
	AgentBuiltin         string
	AgentDetectedF       string
	AgentOKF             string
	AgentMissingF        string
	PathWarnF            string
	DoctorOK             string
	DoctorFailed         string
	GHOKF                string
	GHMissing            string
	AgentMissingRunErrF  string
	AgentUnusableF       string
	ClaudeMissingRunHint string
}

var en = Strings{
	ReportLanguage: "English",
	YesKeys:        []string{"y"},

	ListTitle:          "Reviews",
	ListEmpty:          "No reviews yet. Press n to start one.",
	ListHelp:           "←↓↑→/hjkl move · tab repositories · [ ] repository · enter open · n new · d delete · s settings · r refresh · q quit",
	ListAll:            "All",
	ListDeleted:        "deleted",
	ListDeleteErrF:     "could not delete: %s",
	ListStopErrF:       "could not stop the review: %s",
	ListReadErrF:       "could not read history: %s",
	DeleteTitle:        "Delete this review?",
	DeleteRunningTitle: "This review is still running. Stop and delete it?",
	DeleteNote:         "The report and the chat are deleted; the repository is not touched.",
	HelpDelete:         "y delete · n/esc cancel",
	StatusRunning:      "running",
	StatusDone:         "done",
	StatusFailed:       "failed",
	AgoJustNow:         "just now",
	AgoMinutesF:        "%dm ago",
	AgoHoursF:          "%dh ago",
	AgoDaysF:           "%dd ago",
	QuitPending:        "A question is still being answered; the answer will be lost if you quit.",
	QuitConfirm:        "Quit? (y/n)",
	AnswerInterrupted:  "answer interrupted: the TUI was closed before it arrived",

	FormTitle:         "New review",
	FieldRepo:         "Repository",
	FieldBranch:       "Branch",
	FieldBase:         "Compare with",
	FieldModel:        "Model",
	FieldDesc:         "Task description",
	PlaceholderRepo:   "path to a git repository",
	PlaceholderBranch: "branch or PR link, e.g. feature/login",
	PlaceholderDesc:   "optional: what the change should do (paste the ticket text)",
	ModelFromAgent:    "agent's",
	ModelDefault:      "default",
	FormBusy:          "checking branches and starting the review…",
	FormBusyPR:        "finding or cloning the repository, fetching the PR…",
	HelpForm:          "tab/↑↓ field · enter next · ctrl+s start · esc back",
	HelpFormBase:      "enter start · tab/↑↓ field (description, advanced settings) · ctrl+s start · esc back",
	HelpFormModel:     "←→ choose · enter start · tab/↑↓ field · esc back",
	FieldAdvanced:     "Advanced settings",
	FieldReportLang:   "Report language",
	HelpFormAdvanced:  "enter/space show or hide · tab/↑↓ field · ctrl+s start · esc back",
	HelpFormAgents:    "enter/space choose agents · tab/↑↓ field · ctrl+s start · esc back",
	HelpFormDesc:      "tab/shift+tab field · ctrl+s start · esc back",

	SettingsTitle:      "Settings",
	FieldEngine:        "Review with",
	FieldLanguage:      "Language",
	FieldAgents:        "Agents",
	FieldStrategy:      "Several agents",
	StrategyMerge:      "merge into one reviewer",
	StrategyParallel:   "each on its own, one report",
	StrategyOneAgent:   "(matters with 2+ agents)",
	HelpSettingsAgents: "enter/space choose agents · tab/↑↓ field · ctrl+s save · esc back",
	AgentCodexNote:     "Codex has no agents: it follows the chosen agents' instructions (plugin agents don't work)",
	HelpSettings:       "←→ choose · tab/↑↓ field · enter/ctrl+s save · esc back",
	AgentBuiltinLabel:  "built-in",
	AgentAutoLabel:     "auto (by changed files)",
	AgentBundled:       "bundled",
	AgentChooseHint:    "enter — choose",
	AgentFilterHint:    "/ filter",
	AgentNoMatch:       "nothing found",
	HelpAgentPicker:    "↑↓/jk move · space check (none = built-in) · / filter · enter done · esc cancel",
	HelpAgentFilter:    "type to filter · ↑↓ move · enter done · esc clear",
	CustomChoice:       "custom…",
	HelpSettingsInput:  "type a name (e.g. plugin:agent or a full model name) · enter ok · esc cancel",
	SettingsSavedF:     "settings saved to %s",
	SettingsSaveErrF:   "could not save settings: %s",

	AskPlaceholder:       "Ask about the review… (enter to send, alt+enter for a new line)",
	TaskHeading:          "Task description",
	ReviewRunning:        "_The review is running. You can quit the TUI; it will continue in the background._",
	ReviewFailed:         "**The review failed:**",
	QuestionsHeading:     "Questions",
	You:                  "You",
	ErrorLabel:           "Error",
	HeaderModelF:         "model: %s",
	DateFormat:           "Jan 2 15:04",
	Answering:            "answering…",
	HelpDetail:           "↑↓/pgup/pgdn scroll · f suggestions · esc back",
	HelpDetailAsk:        "enter ask · tab switch input/text · ctrl+f suggestions · ↑↓/pgup/pgdn scroll · esc back",
	FindingsTitle:        "Suggestions",
	FindingsLoading:      "splitting the review into suggestions…",
	FindingsEmpty:        "The review asks for no changes. R tries again.",
	HelpFindings:         "←↓↑→/hjkl move · enter open · space pick · c copy prompt · a run agent · R redo · esc back",
	HelpFindingCard:      "↑↓ scroll · ←→/hl previous/next · c copy prompt · a run agent · esc back",
	SevCritical:          "critical",
	SevMajor:             "major",
	SevMinor:             "minor",
	SevNit:               "nit",
	FindingWhere:         "Where",
	FindingProblem:       "Problem",
	FindingFix:           "Suggested fix",
	FindingPrompt:        "Prompt for an agent (c copies it)",
	FindingAgentRunsF:    "agent ×%d",
	CopiedF:              "prompt copied to the clipboard (suggestions: %d)",
	CopyErrF:             "could not copy: %v",
	FixTitleF:            "Run %s to fix (suggestions: %d)",
	FixBranchF:           "the branch switches: %s → %s",
	FixSameBranchF:       "branch %s is already checked out",
	FixDetached:          "(no branch)",
	FixDirtyF:            "%d uncommitted changes:",
	HelpFixDirty:         "s git stash them · c commit them · esc cancel",
	HelpFixClean:         "enter run · esc cancel",
	FixCommitPrompt:      "Commit message:",
	HelpFixCommit:        "enter commit · esc back",
	FixStashMsgF:         "deez-review: before fixing %s",
	AgentDoneF:           "agent finished; branch %s is checked out",
	AgentStashedNote:     "your changes are in git stash (git stash pop)",
	AgentErrF:            "agent: %v",
	FixCommitErrF:        "commit failed: %v",
	AgentStashedBackF:    "your changes are in git stash: git switch %s && git stash pop",
	FixChecking:          "checking the branch and the folder…",
	HelpFixCancel:        "esc cancel",
	FixDivergedF:         "local %[1]s and origin/%[1]s have both moved on: the agent works on your local branch, the review saw origin's",
	FixClonedNote:        "this repository was cloned by deez-review from a PR link: its code is not yours, so check what the agent does",
	FixUntrackedF:        "untracked files stay in the folder: %d",
	HelpFixDirtyDetached: "s git stash them · esc cancel (no commit on a detached HEAD)",
	HelpFixRetry:         "enter try again · esc cancel",
	HelpBack:             "esc back",

	ErrNoBranch:       "enter a branch",
	ErrBranchMissingF: "branch %q not found locally or on origin",
	ErrNotDone:        "you can ask questions only about a finished review",
	ErrEmptyQuestion:  "empty question",
	ErrPRRepoF:        "this pull request is in %s, but origin here is %s; run deez-review inside a clone of %s",
	ErrPRFetchF:       "could not fetch pull request #%d from origin: %v",
	ErrPRCloneF:       "no clone of %s found, and cloning it failed: %v. Check access (gh auth login) or pass the folder of a clone",
	PlaceholderRepoPR: "optional for a PR link: found or cloned automatically",

	CLIStartingF: "Reviewing %s → %s with %s, model %s (id %s)...\n",

	DoctorFirstRun:       "First run: checking the environment.",
	ClaudeOKF:            "Claude Code CLI: %s",
	ClaudeMissing:        "Claude Code CLI not found in PATH. Install it: https://docs.claude.com/en/docs/claude-code/setup",
	CodexOKF:             "Codex CLI: %s",
	CodexMissing:         "Codex CLI not found in PATH. Install it: https://github.com/openai/codex",
	GitOK:                "git found",
	GitMissing:           "git not found in PATH",
	DirsOKF:              "config: %s · data: %s",
	DirsErrF:             "cannot create directories: %s",
	MigratedF:            "moved review history from %s to %s",
	MigrateSkippedF:      "review history not moved: %s",
	PressEnter:           "Press Enter to open deez-review…",
	ConfigCreatedF:       "created config %s",
	ConfigExistsF:        "config %s",
	ConfigErrF:           "config: %s",
	AgentBuiltin:         "agent: built-in reviewer (pick your own Claude agent in the settings: s in the TUI)",
	AgentDetectedF:       "agent: found your %q agent and set it in the config",
	AgentOKF:             "agent: %s",
	AgentMissingF:        "agent %q not found in ~/.claude/agents; it may still come from a plugin or a repository's .claude/agents",
	PathWarnF:            "%s is not in PATH; add it to run deez-review from anywhere",
	DoctorOK:             "All set. Run deez-review inside a git repository.",
	DoctorFailed:         "Fix the problems above and run deez-review doctor again.",
	GHOKF:                "gh: %s (PR links get their base branch and description)",
	GHMissing:            "gh not found: optional; PR links still work, reviewed against the default branch and without the PR description",
	AgentMissingRunErrF:  "agent %q not found in ~/.claude/agents or %s/.claude/agents; fix it in the settings (s in the TUI) or in %s; empty means the built-in reviewer",
	AgentUnusableF:       "agent %q cannot be used (%v): a plugin agent works only alone and only with Claude; pick another one in the settings",
	ClaudeMissingRunHint: "run deez-review doctor for details",
}

var ru = Strings{
	ReportLanguage: "Russian",
	YesKeys:        []string{"y", "д"},

	ListTitle:          "Ревью",
	ListEmpty:          "Пока нет ни одного ревью. Нажмите n, чтобы запустить.",
	ListHelp:           "←↓↑→/hjkl выбор · tab репозитории · [ ] репозиторий · enter открыть · n новое · d удалить · s настройки · r обновить · q выход",
	ListAll:            "Все",
	ListDeleted:        "удалено",
	ListDeleteErrF:     "не удалось удалить: %s",
	ListStopErrF:       "не удалось остановить ревью: %s",
	ListReadErrF:       "ошибка чтения истории: %s",
	DeleteTitle:        "Удалить это ревью?",
	DeleteRunningTitle: "Ревью ещё идёт. Остановить и удалить?",
	DeleteNote:         "Удалятся отчёт и переписка; репозиторий не трогается.",
	HelpDelete:         "y удалить · n/esc отмена",
	StatusRunning:      "идёт ревью",
	StatusDone:         "готово",
	StatusFailed:       "ошибка",
	AgoJustNow:         "только что",
	AgoMinutesF:        "%d мин",
	AgoHoursF:          "%d ч",
	AgoDaysF:           "%d д",
	QuitPending:        "Ответ на вопрос ещё не пришёл — при выходе он потеряется.",
	QuitConfirm:        "Выйти? (y/n)",
	AnswerInterrupted:  "ответ прерван: TUI закрыт до получения ответа",

	FormTitle:         "Новое ревью",
	FieldRepo:         "Репозиторий",
	FieldBranch:       "Ветка",
	FieldBase:         "Сравнить с",
	FieldModel:        "Модель",
	FieldDesc:         "Описание задачи",
	PlaceholderRepo:   "путь к git-репозиторию",
	PlaceholderBranch: "ветка или ссылка на PR, например feature/login",
	PlaceholderDesc:   "необязательно: что должна делать задача (можно вставить текст из тикета)",
	ModelFromAgent:    "из агента",
	ModelDefault:      "по умолчанию",
	FormBusy:          "проверяю ветки и запускаю ревью…",
	FormBusyPR:        "ищу или клонирую репозиторий, получаю PR…",
	HelpForm:          "tab/↑↓ поле · enter дальше · ctrl+s запустить · esc назад",
	HelpFormBase:      "enter запустить · tab/↑↓ поле (описание, дополнительно) · ctrl+s запустить · esc назад",
	HelpFormModel:     "←→ выбрать · enter запустить · tab/↑↓ поле · esc назад",
	FieldAdvanced:     "Дополнительно",
	FieldReportLang:   "Язык отчёта",
	HelpFormAdvanced:  "enter/пробел показать или скрыть · tab/↑↓ поле · ctrl+s запустить · esc назад",
	HelpFormAgents:    "enter/пробел выбрать агентов · tab/↑↓ поле · ctrl+s запустить · esc назад",
	HelpFormDesc:      "tab/shift+tab поле · ctrl+s запустить · esc назад",

	SettingsTitle:      "Настройки",
	FieldEngine:        "Ревьюит",
	FieldLanguage:      "Язык",
	FieldAgents:        "Агенты",
	FieldStrategy:      "Несколько агентов",
	StrategyMerge:      "объединить в одного ревьюера",
	StrategyParallel:   "каждый отдельно, общий отчёт",
	StrategyOneAgent:   "(важно при 2+ агентах)",
	HelpSettingsAgents: "enter/пробел выбрать агентов · tab/↑↓ поле · ctrl+s сохранить · esc назад",
	AgentCodexNote:     "У Codex нет агентов: он следует инструкциям выбранных агентов (агенты плагинов не подходят)",
	HelpSettings:       "←→ выбрать · tab/↑↓ поле · enter/ctrl+s сохранить · esc назад",
	AgentBuiltinLabel:  "встроенный",
	AgentAutoLabel:     "авто (по изменённым файлам)",
	AgentBundled:       "из комплекта",
	AgentChooseHint:    "enter — выбрать",
	AgentFilterHint:    "/ фильтр",
	AgentNoMatch:       "ничего не найдено",
	HelpAgentPicker:    "↑↓/jk курсор · пробел отметить (ничего = встроенный) · / фильтр · enter готово · esc отмена",
	HelpAgentFilter:    "введите текст · ↑↓ курсор · enter готово · esc очистить",
	CustomChoice:       "своё…",
	HelpSettingsInput:  "введите имя (например plugin:agent или полное имя модели) · enter ок · esc отмена",
	SettingsSavedF:     "настройки сохранены в %s",
	SettingsSaveErrF:   "не удалось сохранить настройки: %s",

	AskPlaceholder:       "Вопрос по ревью… (enter — отправить, alt+enter — новая строка)",
	TaskHeading:          "Описание задачи",
	ReviewRunning:        "_Ревью выполняется. Можно выйти из TUI: оно продолжится в фоне._",
	ReviewFailed:         "**Ревью завершилось с ошибкой:**",
	QuestionsHeading:     "Вопросы",
	You:                  "Вы",
	ErrorLabel:           "Ошибка",
	HeaderModelF:         "модель: %s",
	DateFormat:           "02.01 15:04",
	Answering:            "отвечает…",
	HelpDetail:           "↑↓/pgup/pgdn прокрутка · f предложения · esc назад",
	HelpDetailAsk:        "enter спросить · tab ввод/текст · ctrl+f предложения · ↑↓/pgup/pgdn прокрутка · esc назад",
	FindingsTitle:        "Предложения",
	FindingsLoading:      "разбираю ревью на предложения…",
	FindingsEmpty:        "Ревью не предлагает изменений. R — попробовать ещё раз.",
	HelpFindings:         "←↓↑→/hjkl выбор · enter открыть · пробел отметить · c скопировать промпт · a запустить агента · R заново · esc назад",
	HelpFindingCard:      "↑↓ прокрутка · ←→/hl предыдущее/следующее · c скопировать промпт · a запустить агента · esc назад",
	SevCritical:          "критично",
	SevMajor:             "важно",
	SevMinor:             "мелочь",
	SevNit:               "придирка",
	FindingWhere:         "Где",
	FindingProblem:       "Проблема",
	FindingFix:           "Что сделать",
	FindingPrompt:        "Промпт для агента (c — скопировать)",
	FindingAgentRunsF:    "агент ×%d",
	CopiedF:              "промпт скопирован в буфер (предложений: %d)",
	CopyErrF:             "не удалось скопировать: %v",
	FixTitleF:            "Запустить %s для исправления (предложений: %d)",
	FixBranchF:           "ветка переключится: %s → %s",
	FixSameBranchF:       "ветка %s уже открыта",
	FixDetached:          "(без ветки)",
	FixDirtyF:            "незакоммиченных изменений: %d",
	HelpFixDirty:         "s спрятать в git stash · c закоммитить · esc отмена",
	HelpFixClean:         "enter запустить · esc отмена",
	FixCommitPrompt:      "Сообщение коммита:",
	HelpFixCommit:        "enter закоммитить · esc назад",
	FixStashMsgF:         "deez-review: до исправлений %s",
	AgentDoneF:           "агент завершён; открыта ветка %s",
	AgentStashedNote:     "ваши изменения в git stash (git stash pop)",
	AgentErrF:            "агент: %v",
	FixCommitErrF:        "коммит не удался: %v",
	AgentStashedBackF:    "ваши изменения в git stash: git switch %s && git stash pop",
	FixChecking:          "проверяю ветку и папку…",
	HelpFixCancel:        "esc отмена",
	FixDivergedF:         "локальная %[1]s и origin/%[1]s разошлись: агент работает с вашей локальной веткой, а ревью смотрело ветку из origin",
	FixClonedNote:        "этот репозиторий склонировал deez-review по ссылке на PR: код не ваш, следите за тем, что делает агент",
	FixUntrackedF:        "неотслеживаемые файлы останутся в папке: %d",
	HelpFixDirtyDetached: "s спрятать в git stash · esc отмена (без ветки коммит нельзя)",
	HelpFixRetry:         "enter ещё раз · esc отмена",
	HelpBack:             "esc назад",

	ErrNoBranch:       "укажите ветку",
	ErrBranchMissingF: "ветка %q не найдена ни локально, ни в origin",
	ErrNotDone:        "вопросы можно задавать только по завершённому ревью",
	ErrEmptyQuestion:  "пустой вопрос",
	ErrPRRepoF:        "этот pull request в %s, а origin здесь — %s; запустите deez-review в клоне %s",
	ErrPRFetchF:       "не удалось получить pull request #%d из origin: %v",
	ErrPRCloneF:       "клон %s не найден, а склонировать не удалось: %v. Проверьте доступ (gh auth login) или укажите папку с клоном",
	PlaceholderRepoPR: "для ссылки на PR необязательно: найдётся или склонируется сам",

	CLIStartingF: "Ревью %s → %s через %s, модель %s (id %s)...\n",

	DoctorFirstRun:       "Первый запуск: проверяю окружение.",
	ClaudeOKF:            "Claude Code CLI: %s",
	ClaudeMissing:        "Claude Code CLI не найден в PATH. Установка: https://docs.claude.com/en/docs/claude-code/setup",
	CodexOKF:             "Codex CLI: %s",
	CodexMissing:         "Codex CLI не найден в PATH. Установка: https://github.com/openai/codex",
	GitOK:                "git найден",
	GitMissing:           "git не найден в PATH",
	DirsOKF:              "конфиг: %s · данные: %s",
	DirsErrF:             "не удалось создать папки: %s",
	MigratedF:            "история ревью перенесена из %s в %s",
	MigrateSkippedF:      "история ревью не перенесена: %s",
	PressEnter:           "Нажмите Enter, чтобы открыть deez-review…",
	ConfigCreatedF:       "создан конфиг %s",
	ConfigExistsF:        "конфиг %s",
	ConfigErrF:           "конфиг: %s",
	AgentBuiltin:         "агент: встроенный ревьюер (своего агента Claude можно выбрать в настройках: s в TUI)",
	AgentDetectedF:       "агент: найден ваш агент %q, он записан в конфиг",
	AgentOKF:             "агент: %s",
	AgentMissingF:        "агент %q не найден в ~/.claude/agents; он может быть из плагина или из .claude/agents репозитория",
	PathWarnF:            "%s нет в PATH; добавьте, чтобы запускать deez-review из любой папки",
	DoctorOK:             "Всё готово. Запускайте deez-review внутри git-репозитория.",
	DoctorFailed:         "Исправьте проблемы выше и снова запустите deez-review doctor.",
	GHOKF:                "gh: %s (у ссылок на PR берутся базовая ветка и описание)",
	GHMissing:            "gh не найден: не обязателен; ссылки на PR работают, но сравнение идёт с веткой по умолчанию и без описания PR",
	AgentMissingRunErrF:  "агент %q не найден ни в ~/.claude/agents, ни в %s/.claude/agents; исправьте его в настройках (s в TUI) или в %s; пусто — встроенный ревьюер",
	AgentUnusableF:       "агента %q нельзя использовать (%v): агент из плагина работает только один и только с Claude; выберите другого в настройках",
	ClaudeMissingRunHint: "подробности: deez-review doctor",
}

var nl = Strings{
	ReportLanguage: "Dutch",
	YesKeys:        []string{"y", "j"},

	ListTitle:          "Reviews",
	ListEmpty:          "Nog geen reviews. Druk op n om er een te starten.",
	ListHelp:           "←↓↑→/hjkl kiezen · tab repositories · [ ] repository · enter openen · n nieuw · d verwijderen · s instellingen · r vernieuwen · q afsluiten",
	ListAll:            "Alle",
	ListDeleted:        "verwijderd",
	ListDeleteErrF:     "kon niet verwijderen: %s",
	ListStopErrF:       "kon de review niet stoppen: %s",
	ListReadErrF:       "kon de geschiedenis niet lezen: %s",
	DeleteTitle:        "Deze review verwijderen?",
	DeleteRunningTitle: "Deze review loopt nog. Stoppen en verwijderen?",
	DeleteNote:         "Het rapport en de chat worden verwijderd; de repository blijft ongemoeid.",
	HelpDelete:         "j verwijderen · n/esc annuleren",
	StatusRunning:      "bezig",
	StatusDone:         "klaar",
	StatusFailed:       "mislukt",
	AgoJustNow:         "zojuist",
	AgoMinutesF:        "%dm geleden",
	AgoHoursF:          "%du geleden",
	AgoDaysF:           "%dd geleden",
	QuitPending:        "Er wordt nog een vraag beantwoord; het antwoord gaat verloren als je afsluit.",
	QuitConfirm:        "Afsluiten? (j/n)",
	AnswerInterrupted:  "antwoord onderbroken: de TUI werd gesloten voordat het binnenkwam",

	FormTitle:         "Nieuwe review",
	FieldRepo:         "Repository",
	FieldBranch:       "Branch",
	FieldBase:         "Vergelijken met",
	FieldModel:        "Model",
	FieldDesc:         "Taakomschrijving",
	PlaceholderRepo:   "pad naar een git-repository",
	PlaceholderBranch: "branch of PR-link, bijv. feature/login",
	PlaceholderDesc:   "optioneel: wat de wijziging moet doen (plak de tekst van het ticket)",
	ModelFromAgent:    "van de agent",
	ModelDefault:      "standaard",
	FormBusy:          "branches controleren en de review starten…",
	FormBusyPR:        "repository zoeken of klonen, PR ophalen…",
	HelpForm:          "tab/↑↓ veld · enter volgende · ctrl+s starten · esc terug",
	HelpFormBase:      "enter starten · tab/↑↓ veld (omschrijving, geavanceerd) · ctrl+s starten · esc terug",
	HelpFormModel:     "←→ kiezen · enter starten · tab/↑↓ veld · esc terug",
	FieldAdvanced:     "Geavanceerde instellingen",
	FieldReportLang:   "Taal van rapport",
	HelpFormAdvanced:  "enter/spatie tonen of verbergen · tab/↑↓ veld · ctrl+s starten · esc terug",
	HelpFormAgents:    "enter/spatie agents kiezen · tab/↑↓ veld · ctrl+s starten · esc terug",
	HelpFormDesc:      "tab/shift+tab veld · ctrl+s starten · esc terug",

	SettingsTitle:      "Instellingen",
	FieldEngine:        "Review met",
	FieldLanguage:      "Taal",
	FieldAgents:        "Agents",
	FieldStrategy:      "Meerdere agents",
	StrategyMerge:      "samenvoegen tot één reviewer",
	StrategyParallel:   "elk apart, één rapport",
	StrategyOneAgent:   "(telt bij 2+ agents)",
	HelpSettingsAgents: "enter/spatie agents kiezen · tab/↑↓ veld · ctrl+s opslaan · esc terug",
	AgentCodexNote:     "Codex heeft geen agents: het volgt de instructies van de gekozen agents (plugin-agents werken niet)",
	HelpSettings:       "←→ kiezen · tab/↑↓ veld · enter/ctrl+s opslaan · esc terug",
	AgentBuiltinLabel:  "ingebouwd",
	AgentAutoLabel:     "auto (op gewijzigde bestanden)",
	AgentBundled:       "meegeleverd",
	AgentChooseHint:    "enter — kiezen",
	AgentFilterHint:    "/ filter",
	AgentNoMatch:       "niets gevonden",
	HelpAgentPicker:    "↑↓/jk cursor · spatie aanvinken (niets = ingebouwd) · / filter · enter klaar · esc annuleren",
	HelpAgentFilter:    "typ om te filteren · ↑↓ cursor · enter klaar · esc wissen",
	CustomChoice:       "eigen…",
	HelpSettingsInput:  "typ een naam (bijv. plugin:agent of een volledige modelnaam) · enter ok · esc annuleren",
	SettingsSavedF:     "instellingen opgeslagen in %s",
	SettingsSaveErrF:   "kon de instellingen niet opslaan: %s",

	AskPlaceholder:       "Stel een vraag over de review… (enter om te versturen, alt+enter voor een nieuwe regel)",
	TaskHeading:          "Taakomschrijving",
	ReviewRunning:        "_De review loopt. Je kunt de TUI sluiten; hij gaat op de achtergrond door._",
	ReviewFailed:         "**De review is mislukt:**",
	QuestionsHeading:     "Vragen",
	You:                  "Jij",
	ErrorLabel:           "Fout",
	HeaderModelF:         "model: %s",
	DateFormat:           "02-01 15:04",
	Answering:            "bezig met antwoorden…",
	HelpDetail:           "↑↓/pgup/pgdn scrollen · f suggesties · esc terug",
	HelpDetailAsk:        "enter vragen · tab invoer/tekst · ctrl+f suggesties · ↑↓/pgup/pgdn scrollen · esc terug",
	FindingsTitle:        "Suggesties",
	FindingsLoading:      "review opsplitsen in suggesties…",
	FindingsEmpty:        "De review vraagt geen wijzigingen. R probeert opnieuw.",
	HelpFindings:         "←↓↑→/hjkl kiezen · enter openen · spatie aanvinken · c prompt kopiëren · a agent starten · R opnieuw · esc terug",
	HelpFindingCard:      "↑↓ scrollen · ←→/hl vorige/volgende · c prompt kopiëren · a agent starten · esc terug",
	SevCritical:          "kritiek",
	SevMajor:             "belangrijk",
	SevMinor:             "klein",
	SevNit:               "detail",
	FindingWhere:         "Waar",
	FindingProblem:       "Probleem",
	FindingFix:           "Voorgestelde oplossing",
	FindingPrompt:        "Prompt voor een agent (c kopieert)",
	FindingAgentRunsF:    "agent ×%d",
	CopiedF:              "prompt gekopieerd naar het klembord (suggesties: %d)",
	CopyErrF:             "kopiëren mislukt: %v",
	FixTitleF:            "%s starten om te verbeteren (suggesties: %d)",
	FixBranchF:           "de branch wisselt: %s → %s",
	FixSameBranchF:       "branch %s is al uitgecheckt",
	FixDetached:          "(geen branch)",
	FixDirtyF:            "niet-gecommitte wijzigingen: %d",
	HelpFixDirty:         "s in git stash zetten · c committen · esc annuleren",
	HelpFixClean:         "enter starten · esc annuleren",
	FixCommitPrompt:      "Commitbericht:",
	HelpFixCommit:        "enter committen · esc terug",
	FixStashMsgF:         "deez-review: voor verbeteringen van %s",
	AgentDoneF:           "agent klaar; branch %s is uitgecheckt",
	AgentStashedNote:     "je wijzigingen staan in git stash (git stash pop)",
	AgentErrF:            "agent: %v",
	FixCommitErrF:        "commit mislukt: %v",
	AgentStashedBackF:    "je wijzigingen staan in git stash: git switch %s && git stash pop",
	FixChecking:          "branch en map controleren…",
	HelpFixCancel:        "esc annuleren",
	FixDivergedF:         "lokale %[1]s en origin/%[1]s zijn uit elkaar gegaan: de agent werkt op je lokale branch, de review zag die van origin",
	FixClonedNote:        "deez-review kloonde deze repository via een PR-link: de code is niet van jou, let op wat de agent doet",
	FixUntrackedF:        "niet-gevolgde bestanden blijven in de map: %d",
	HelpFixDirtyDetached: "s in git stash zetten · esc annuleren (geen commit zonder branch)",
	HelpFixRetry:         "enter opnieuw · esc annuleren",
	HelpBack:             "esc terug",

	ErrNoBranch:       "vul een branch in",
	ErrBranchMissingF: "branch %q niet gevonden, lokaal noch op origin",
	ErrNotDone:        "je kunt alleen vragen stellen over een afgeronde review",
	ErrEmptyQuestion:  "lege vraag",
	ErrPRRepoF:        "deze pull request staat in %s, maar origin is hier %s; start deez-review in een clone van %s",
	ErrPRFetchF:       "kon pull request #%d niet ophalen van origin: %v",
	ErrPRCloneF:       "geen clone van %s gevonden en klonen mislukte: %v. Controleer de toegang (gh auth login) of geef de map van een clone op",
	PlaceholderRepoPR: "optioneel bij een PR-link: wordt gevonden of gekloond",

	CLIStartingF: "Review van %s → %s met %s, model %s (id %s)...\n",

	DoctorFirstRun:       "Eerste start: de omgeving wordt gecontroleerd.",
	ClaudeOKF:            "Claude Code CLI: %s",
	ClaudeMissing:        "Claude Code CLI niet gevonden in PATH. Installeer het: https://docs.claude.com/en/docs/claude-code/setup",
	CodexOKF:             "Codex CLI: %s",
	CodexMissing:         "Codex CLI niet gevonden in PATH. Installeer het: https://github.com/openai/codex",
	GitOK:                "git gevonden",
	GitMissing:           "git niet gevonden in PATH",
	DirsOKF:              "config: %s · data: %s",
	DirsErrF:             "kan de mappen niet aanmaken: %s",
	MigratedF:            "reviewgeschiedenis verplaatst van %s naar %s",
	MigrateSkippedF:      "reviewgeschiedenis niet verplaatst: %s",
	PressEnter:           "Druk op Enter om deez-review te openen…",
	ConfigCreatedF:       "config %s aangemaakt",
	ConfigExistsF:        "config %s",
	ConfigErrF:           "config: %s",
	AgentBuiltin:         "agent: ingebouwde reviewer (kies je eigen Claude-agent in de instellingen: s in de TUI)",
	AgentDetectedF:       "agent: je agent %q gevonden en in de config gezet",
	AgentOKF:             "agent: %s",
	AgentMissingF:        "agent %q niet gevonden in ~/.claude/agents; hij kan nog uit een plugin of uit .claude/agents van een repository komen",
	PathWarnF:            "%s staat niet in PATH; voeg het toe om deez-review overal te kunnen starten",
	DoctorOK:             "Alles klaar. Start deez-review in een git-repository.",
	DoctorFailed:         "Los de problemen hierboven op en voer deez-review doctor opnieuw uit.",
	GHOKF:                "gh: %s (PR-links krijgen hun basisbranch en omschrijving)",
	GHMissing:            "gh niet gevonden: optioneel; PR-links werken nog, vergeleken met de standaardbranch en zonder PR-omschrijving",
	AgentMissingRunErrF:  "agent %q niet gevonden in ~/.claude/agents of %s/.claude/agents; pas het aan in de instellingen (s in de TUI) of in %s; leeg betekent de ingebouwde reviewer",
	AgentUnusableF:       "agent %q kan niet worden gebruikt (%v): een plugin-agent werkt alleen in zijn eentje en alleen met Claude; kies een andere in de instellingen",
	ClaudeMissingRunHint: "voer deez-review doctor uit voor details",
}

// For returns the strings for lang, falling back to English.
func For(lang string) *Strings {
	switch lang {
	case "ru":
		return &ru
	case "nl":
		return &nl
	}
	return &en
}

// IsYes reports whether key confirms a y/n question.
func (s *Strings) IsYes(key string) bool { return slices.Contains(s.YesKeys, key) }

// Error translates known errors; others keep their own text.
func (s *Strings) Error(err error) string {
	var nf *gitx.BranchNotFoundError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &nf):
		return fmt.Sprintf(s.ErrBranchMissingF, nf.Name)
	case errors.Is(err, runner.ErrNoBranch):
		return s.ErrNoBranch
	case errors.Is(err, runner.ErrNotDone):
		return s.ErrNotDone
	case errors.Is(err, runner.ErrEmptyQuestion):
		return s.ErrEmptyQuestion
	}
	var repoErr *runner.PRRepoError
	var fetchErr *runner.PRFetchError
	var cloneErr *runner.PRCloneError
	switch {
	case errors.As(err, &cloneErr):
		return fmt.Sprintf(s.ErrPRCloneF, cloneErr.Repo, cloneErr.Err)
	case errors.As(err, &repoErr):
		return fmt.Sprintf(s.ErrPRRepoF, repoErr.PR, repoErr.Remote, repoErr.PR)
	case errors.As(err, &fetchErr):
		return fmt.Sprintf(s.ErrPRFetchF, fetchErr.Number, fetchErr.Err)
	}
	return err.Error()
}
