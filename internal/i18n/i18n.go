// Package i18n holds every user-facing string in English and Russian.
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
	ListTitle         string
	ListEmpty         string
	ListHelp          string
	ListDeleted       string
	ListDeleteErrF    string
	ListStopErrF      string
	ListReadErrF      string
	ConfirmDeleteF    string
	ConfirmStopDelF   string
	StatusRunning     string
	StatusDone        string
	StatusFailed      string
	AgoJustNow        string
	AgoMinutesF       string
	AgoHoursF         string
	AgoDaysF          string
	QuitPending       string
	QuitConfirm       string
	AnswerInterrupted string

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
	HelpForm          string
	HelpFormBase      string
	HelpFormModel     string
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
	CustomChoice       string
	HelpSettingsInput  string
	SettingsSavedF     string
	SettingsSaveErrF   string

	// Review screen.
	AskPlaceholder   string
	TaskHeading      string
	ReviewRunning    string
	ReviewFailed     string
	QuestionsHeading string
	You              string
	ErrorLabel       string
	HeaderModelF     string
	DateFormat       string
	Answering        string
	HelpDetail       string
	HelpDetailAsk    string
	HelpBack         string

	// Errors.
	ErrNoBranch       string
	ErrBranchMissingF string
	ErrNotDone        string
	ErrEmptyQuestion  string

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
	AgentMissingRunErrF  string
	AgentUnusableF       string
	ClaudeMissingRunHint string
}

var en = Strings{
	ReportLanguage: "English",
	YesKeys:        []string{"y"},

	ListTitle:         "Reviews",
	ListEmpty:         "No reviews yet. Press n to start one.",
	ListHelp:          "n new · enter open · d delete · s settings · r refresh · q quit",
	ListDeleted:       "deleted",
	ListDeleteErrF:    "could not delete: %s",
	ListStopErrF:      "could not stop the review: %s",
	ListReadErrF:      "could not read history: %s",
	ConfirmDeleteF:    "Delete review %s → %s? (y/n)",
	ConfirmStopDelF:   "Review %s → %s is still running. Stop and delete it? (y/n)",
	StatusRunning:     "running",
	StatusDone:        "done",
	StatusFailed:      "failed",
	AgoJustNow:        "just now",
	AgoMinutesF:       "%dm ago",
	AgoHoursF:         "%dh ago",
	AgoDaysF:          "%dd ago",
	QuitPending:       "A question is still being answered; the answer will be lost if you quit.",
	QuitConfirm:       "Quit? (y/n)",
	AnswerInterrupted: "answer interrupted: the TUI was closed before it arrived",

	FormTitle:         "New review",
	FieldRepo:         "Repository",
	FieldBranch:       "Branch",
	FieldBase:         "Compare with",
	FieldModel:        "Model",
	FieldDesc:         "Task description",
	PlaceholderRepo:   "path to a git repository",
	PlaceholderBranch: "e.g. feature/login",
	PlaceholderDesc:   "optional: what the change should do (paste the ticket text)",
	ModelFromAgent:    "agent's",
	ModelDefault:      "default",
	FormBusy:          "checking branches and starting the review…",
	HelpForm:          "tab/↑↓ field · enter next · ctrl+s start · esc back",
	HelpFormBase:      "enter start · tab/↑↓ field (model, description) · ctrl+s start · esc back",
	HelpFormModel:     "←→ choose model · enter start · tab/↑↓ field · esc back",
	HelpFormDesc:      "tab/shift+tab field · ctrl+s start · esc back",

	SettingsTitle:      "Settings",
	FieldEngine:        "Review with",
	FieldLanguage:      "Language",
	FieldAgents:        "Agents",
	FieldStrategy:      "Several agents",
	StrategyMerge:      "merge into one reviewer",
	StrategyParallel:   "each on its own, one report",
	StrategyOneAgent:   "(matters with 2+ agents)",
	HelpSettingsAgents: "←→ move · space check/uncheck (nothing checked = built-in) · enter on custom… types a name · tab/↑↓ field · ctrl+s save · esc back",
	AgentCodexNote:     "Codex has no agents: it follows the chosen agents' instructions (plugin agents don't work)",
	HelpSettings:       "←→ choose · tab/↑↓ field · enter/ctrl+s save · esc back",
	AgentBuiltinLabel:  "built-in",
	CustomChoice:       "custom…",
	HelpSettingsInput:  "type a name (e.g. plugin:agent or a full model name) · enter ok · esc cancel",
	SettingsSavedF:     "settings saved to %s",
	SettingsSaveErrF:   "could not save settings: %s",

	AskPlaceholder:   "Ask about the review… (enter to send, alt+enter for a new line)",
	TaskHeading:      "Task description",
	ReviewRunning:    "_The review is running. You can quit the TUI; it will continue in the background._",
	ReviewFailed:     "**The review failed:**",
	QuestionsHeading: "Questions",
	You:              "You",
	ErrorLabel:       "Error",
	HeaderModelF:     "model: %s",
	DateFormat:       "Jan 2 15:04",
	Answering:        "answering…",
	HelpDetail:       "↑↓/pgup/pgdn scroll · esc back",
	HelpDetailAsk:    "enter ask · tab switch input/text · pgup/pgdn scroll · esc back",
	HelpBack:         "esc back",

	ErrNoBranch:       "enter a branch",
	ErrBranchMissingF: "branch %q not found locally or on origin",
	ErrNotDone:        "you can ask questions only about a finished review",
	ErrEmptyQuestion:  "empty question",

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
	AgentMissingRunErrF:  "agent %q not found in ~/.claude/agents or %s/.claude/agents; fix it in the settings (s in the TUI) or in %s; empty means the built-in reviewer",
	AgentUnusableF:       "agent %q cannot be used (%v): a plugin agent works only alone and only with Claude; pick another one in the settings",
	ClaudeMissingRunHint: "run deez-review doctor for details",
}

var ru = Strings{
	ReportLanguage: "Russian",
	YesKeys:        []string{"y", "д"},

	ListTitle:         "Ревью",
	ListEmpty:         "Пока нет ни одного ревью. Нажмите n, чтобы запустить.",
	ListHelp:          "n новое · enter открыть · d удалить · s настройки · r обновить · q выход",
	ListDeleted:       "удалено",
	ListDeleteErrF:    "не удалось удалить: %s",
	ListStopErrF:      "не удалось остановить ревью: %s",
	ListReadErrF:      "ошибка чтения истории: %s",
	ConfirmDeleteF:    "Удалить ревью %s → %s? (y/n)",
	ConfirmStopDelF:   "Ревью %s → %s ещё идёт. Остановить и удалить? (y/n)",
	StatusRunning:     "идёт ревью",
	StatusDone:        "готово",
	StatusFailed:      "ошибка",
	AgoJustNow:        "только что",
	AgoMinutesF:       "%d мин",
	AgoHoursF:         "%d ч",
	AgoDaysF:          "%d д",
	QuitPending:       "Ответ на вопрос ещё не пришёл — при выходе он потеряется.",
	QuitConfirm:       "Выйти? (y/n)",
	AnswerInterrupted: "ответ прерван: TUI закрыт до получения ответа",

	FormTitle:         "Новое ревью",
	FieldRepo:         "Репозиторий",
	FieldBranch:       "Ветка",
	FieldBase:         "Сравнить с",
	FieldModel:        "Модель",
	FieldDesc:         "Описание задачи",
	PlaceholderRepo:   "путь к git-репозиторию",
	PlaceholderBranch: "например feature/login",
	PlaceholderDesc:   "необязательно: что должна делать задача (можно вставить текст из тикета)",
	ModelFromAgent:    "из агента",
	ModelDefault:      "по умолчанию",
	FormBusy:          "проверяю ветки и запускаю ревью…",
	HelpForm:          "tab/↑↓ поле · enter дальше · ctrl+s запустить · esc назад",
	HelpFormBase:      "enter запустить · tab/↑↓ поле (модель, описание) · ctrl+s запустить · esc назад",
	HelpFormModel:     "←→ выбрать модель · enter запустить · tab/↑↓ поле · esc назад",
	HelpFormDesc:      "tab/shift+tab поле · ctrl+s запустить · esc назад",

	SettingsTitle:      "Настройки",
	FieldEngine:        "Ревьюит",
	FieldLanguage:      "Язык",
	FieldAgents:        "Агенты",
	FieldStrategy:      "Несколько агентов",
	StrategyMerge:      "объединить в одного ревьюера",
	StrategyParallel:   "каждый отдельно, общий отчёт",
	StrategyOneAgent:   "(важно при 2+ агентах)",
	HelpSettingsAgents: "←→ курсор · пробел отметить/снять (ничего не отмечено = встроенный) · enter на «своё…» — ввести имя · tab/↑↓ поле · ctrl+s сохранить · esc назад",
	AgentCodexNote:     "У Codex нет агентов: он следует инструкциям выбранных агентов (агенты плагинов не подходят)",
	HelpSettings:       "←→ выбрать · tab/↑↓ поле · enter/ctrl+s сохранить · esc назад",
	AgentBuiltinLabel:  "встроенный",
	CustomChoice:       "своё…",
	HelpSettingsInput:  "введите имя (например plugin:agent или полное имя модели) · enter ок · esc отмена",
	SettingsSavedF:     "настройки сохранены в %s",
	SettingsSaveErrF:   "не удалось сохранить настройки: %s",

	AskPlaceholder:   "Вопрос по ревью… (enter — отправить, alt+enter — новая строка)",
	TaskHeading:      "Описание задачи",
	ReviewRunning:    "_Ревью выполняется. Можно выйти из TUI: оно продолжится в фоне._",
	ReviewFailed:     "**Ревью завершилось с ошибкой:**",
	QuestionsHeading: "Вопросы",
	You:              "Вы",
	ErrorLabel:       "Ошибка",
	HeaderModelF:     "модель: %s",
	DateFormat:       "02.01 15:04",
	Answering:        "отвечает…",
	HelpDetail:       "↑↓/pgup/pgdn прокрутка · esc назад",
	HelpDetailAsk:    "enter спросить · tab фокус ввод/текст · pgup/pgdn прокрутка · esc назад",
	HelpBack:         "esc назад",

	ErrNoBranch:       "укажите ветку",
	ErrBranchMissingF: "ветка %q не найдена ни локально, ни в origin",
	ErrNotDone:        "вопросы можно задавать только по завершённому ревью",
	ErrEmptyQuestion:  "пустой вопрос",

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
	AgentMissingRunErrF:  "агент %q не найден ни в ~/.claude/agents, ни в %s/.claude/agents; исправьте его в настройках (s в TUI) или в %s; пусто — встроенный ревьюер",
	AgentUnusableF:       "агента %q нельзя использовать (%v): агент из плагина работает только один и только с Claude; выберите другого в настройках",
	ClaudeMissingRunHint: "подробности: deez-review doctor",
}

// For returns the strings for lang, falling back to English.
func For(lang string) *Strings {
	if lang == "ru" {
		return &ru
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
	return err.Error()
}
