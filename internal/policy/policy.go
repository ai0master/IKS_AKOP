// Package policy описує, що дозволено кожній ролі (док. 17 пакета вимог): «заборонено все, що не дозволено».
// Права = роль × операція (маршрут) × стан справи; стан і призначення перевіряють обробники через допоміжні функції.
package policy

import (
	"sort"
	"strings"

	"akop/internal/project"
)

// Літери ролей у таблицях нижче.
const (
	A = 'A' // адмін
	Q = 'Q' // координатор якості
	H = 'H' // керівник підрозділу
	G = 'G' // гарант
	E = 'E' // виконавець
	I = 'I' // внутрішній аудитор
	X = 'X' // зовнішній експерт
)

// Role — опис ролі для інтерфейсу.
type Role struct {
	ID    string `json:"id"`
	Short string `json:"short"`
	Title string `json:"title"`
	About string `json:"about"`
	Home  string `json:"home"` // вкладка, з якої починається робота
}

// Roles — перелік ролей у порядку показу.
var Roles = []Role{
	{project.RoleGuarantor, "Гарант", "Гарант освітньої програми", "Готує справу: призначає виконавців, збирає тексти й докази, веде справу до подання в НАЗЯВО.", "overview"},
	{project.RoleExecutor, "Виконавець", "Відповідальний виконавець (НПП, підрозділ)", "Пише тексти й додає докази лише для призначених йому полів, передає їх на перевірку гаранту.", "tasks"},
	{project.RoleAuditor, "Аудитор", "Внутрішній аудитор", "Перевіряє тексти й докази, додає зауваження, верифікує поля. Тексти не редагує.", "audit"},
	{project.RoleHead, "Керівник", "Керівник підрозділу", "Переглядає справу та погоджує її на своїх кроках маршруту.", "approval"},
	{project.RoleQuality, "Координатор", "Координатор забезпечення якості", "Веде справи всього університету: запускає етапи, вносить подання, рішення, план заходів.", "overview"},
	{project.RoleAdmin, "Адмін", "Адміністратор", "Налаштування, журнал безпеки; не змінює змісту справ і не погоджує.", "overview"},
	{project.RoleExpert, "Експерт", "Зовнішній експерт (лише читання)", "Бачить лише верифіковані матеріали справи.", "fill"},
}

// Label повертає коротку назву ролі.
func Label(role string) string {
	for _, r := range Roles {
		if r.ID == role {
			return r.Short
		}
	}
	return role
}

// Valid: чи відома роль.
func Valid(role string) bool {
	for _, r := range Roles {
		if r.ID == role {
			return true
		}
	}
	return false
}

func letter(role string) byte {
	switch role {
	case project.RoleAdmin:
		return A
	case project.RoleQuality:
		return Q
	case project.RoleHead:
		return H
	case project.RoleGuarantor:
		return G
	case project.RoleExecutor:
		return E
	case project.RoleAuditor:
		return I
	case project.RoleExpert:
		return X
	}
	return 0
}

const all = "AQHGEIX"

// Routes — ролі за маршрутами API. Маршрут, якого тут немає, недоступний нікому.
var Routes = map[string]string{
	// система й користувач
	"GET /api/about":     all,
	"GET /api/framework": all,
	"GET /api/project":   all,
	"GET /api/me":        all,
	"PUT /api/me":        all,
	"PUT /api/lang":      all,
	"POST /api/project":  "AQHGEI",
	"GET /api/audit":     "A",

	// тексти полів і їх життєвий цикл
	"PUT /api/answers/{code}":          "AQGE",
	"POST /api/answers/{code}/ready":   "AQGE",
	"POST /api/answers/{code}/mark":    "AQG",
	"POST /api/answers/{code}/verify":  "I",
	"PUT /api/answers/{code}/assignee": "AQG",

	// v15: подання гаранту, історія версій тексту
	"POST /api/answers/{code}/submit":  "AQGE",
	"GET /api/answers/{code}/history":  "AQHGEIX",
	"GET /api/answers/{code}/diff":     "AQHGEIX",
	"POST /api/answers/{code}/restore": "AQGE",

	// v15: паспорт ОП і ключові дати, аудитори й оцінки критеріїв, запити експертної групи
	"PUT /api/passport":         "AQG",
	"POST /api/auditors":        "AQG",
	"PUT /api/scores/{section}": "QI",
	"POST /api/requests":        "AQG",
	"PUT /api/requests/{id}":    "AQG",
	"DELETE /api/requests/{id}": "AQG",

	// стан справи
	"POST /api/case/state":       "AQGI",
	"POST /api/case/submission":  "AQG",
	"POST /api/case/publication": "AQG",
	"POST /api/case/decision":    "AQ",
	"POST /api/approval/decide":  "QH",

	// зауваження аудиту
	"GET /api/comments":      "AQHGEI",
	"POST /api/comments":     "AQHGEI",
	"PUT /api/comments/{id}": "AQGI",

	// пакет перенесення, готовність
	"GET /api/transfer":            "AQG",
	"GET /api/package/{name}":      "AQHGI",
	"POST /api/syllabus/analyze":   "AQGI",
	"POST /api/syllabus/comments":  "AQGI",
	"DELETE /api/syllabus/{key}":   "AQG",
	"GET /api/notifications":       "AQHGEIX",
	"POST /api/notifications/read": "AQHGEI",
	"GET /api/readiness":           "AQHGI",

	// матриця ПРН
	"GET /api/matrix":                   "AQHGI",
	"POST /api/matrix/parse":            "AQG",
	"POST /api/matrix/import":           "AQG",
	"POST /api/matrix/scan":             "AQG",
	"PUT /api/matrix/components/{code}": "AQG",
	"DELETE /api/matrix":                "AQG",

	// терміни
	"GET /api/calendar":          "AQHGEI",
	"GET /api/calendar.ics":      "AQHGEI",
	"POST /api/deadlines":        "AQG",
	"PUT /api/deadlines/{id}":    "AQG",
	"DELETE /api/deadlines/{id}": "AQG",

	// версії
	"GET /api/snapshots":               "AQHGI",
	"POST /api/snapshots":              "AQG",
	"DELETE /api/snapshots/{id}":       "AQG",
	"GET /api/snapshots/{id}/diff":     "AQHGI",
	"POST /api/snapshots/{id}/restore": "AQG",

	// докази
	"POST /api/evidence/file":         "AQGE",
	"POST /api/evidence/url":          "AQGE",
	"POST /api/evidence/{id}/link":    "AQGE",
	"DELETE /api/evidence/{id}":       "AQGE",
	"POST /api/evidence/{id}/version": "AQGE",
	"POST /api/evidence/{id}/sync":    "AQGE",
	"POST /api/links/check":           "AQG",

	// v15: бібліотека інституційних документів
	"GET /api/library":               "AQHGEI",
	"POST /api/library/file":         "AQG",
	"POST /api/library/url":          "AQG",
	"PUT /api/library/{id}":          "AQG",
	"POST /api/library/{id}/version": "AQG",
	"DELETE /api/library/{id}":       "AQG",
	"GET /api/library/{id}/file":     "AQHGEI",
	"POST /api/library/{id}/attach":  "AQGE",
	"GET /api/evidence/{id}/file":    all,
	"PUT /api/evidence/{id}/text":    "AQGE",
	"POST /api/facts":                "AQGE",
	"PUT /api/facts/{id}":            "AQGE",
	"DELETE /api/facts/{id}":         "AQGE",

	// обмін файлами .akop
	"GET /api/export":          "AQHGEI",
	"POST /api/import":         all,
	"POST /api/import/apply":   "AQG",
	"POST /api/import/replace": all,

	// налаштування й помічник
	"GET /api/settings":        "AQHGEI",
	"PUT /api/settings":        "AQG",
	"POST /api/data/open":      "AQG",
	"PUT /api/settings/cloud":  "AQG",
	"PUT /api/settings/active": "AQG",
	"PUT /api/settings/hybrid": "AQG",
	"GET /api/ai/status":       all,
	"POST /api/ai/probe":       "AQG",
	"POST /api/ai/matrix":      "AQG",
	"POST /api/ai/review":      "AQGI",
	"POST /api/ai/review2":     "AQGI",
	"POST /api/ai/chat":        "AQGE",
	"GET /api/chat/{code}":     "AQGE",
	"DELETE /api/chat/{code}":  "AQGE",
	"POST /api/ai/outline":     "AQGE",
	"POST /api/ai/draft":       "AQGE",
	"POST /api/ai/factcheck":   "AQGI",
	"GET /api/guide/{code}":    all,
	"GET /api/prompt/{code}":   "AQGEI",

	// зауваження експертів і план заходів
	"POST /api/expert/import":  "AQ",
	"POST /api/remarks":        "AQ",
	"PUT /api/remarks/{id}":    "AQG",
	"DELETE /api/remarks/{id}": "AQ",
	"GET /api/remarks/report":  "AQHG",

	// джерела ОП (локальні файли гаранта)
	"GET /api/sources":         "AQHGEI",
	"POST /api/sources/file":   "AQG",
	"POST /api/sources/text":   "AQG",
	"DELETE /api/sources/{id}": "AQG",
}

// Known: чи є маршрут у таблиці.
func Known(pattern string) bool { _, ok := Routes[pattern]; return ok }

// Allowed: чи дозволено ролі маршрут.
func Allowed(role, pattern string) bool {
	l := letter(role)
	return l != 0 && strings.IndexByte(Routes[pattern], l) >= 0
}

// Patterns повертає всі маршрути таблиці (відсортовано) — для тестів.
func Patterns() []string {
	var out []string
	for k := range Routes {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// RolesFor повертає ролі, яким дозволено маршрут.
func RolesFor(pattern string) []string {
	var out []string
	for _, r := range Roles {
		if Allowed(r.ID, pattern) {
			out = append(out, r.ID)
		}
	}
	return out
}

// Transitions — хто може виконувати ручні переходи стану (док. 17, розд. 4).
// Відкрите рішення №1 пакета вимог (чи може гарант сам передавати справу на аудит) тут вирішено «так»: застосунок локальний.
var Transitions = map[string]string{
	project.StateDraft + ">" + project.StateSelfAssessment:          "AQG",
	project.StateSelfAssessment + ">" + project.StateInternalAudit:  "AQG",
	project.StateInternalAudit + ">" + project.StateRevision:        "AQI",
	project.StateInternalAudit + ">" + project.StateApprovalPending: "AQG",
	project.StateRevision + ">" + project.StateInternalAudit:        "AQG",
	project.StateRevision + ">" + project.StateApprovalPending:      "AQG",
	project.StateReady + ">" + project.StateRevision:                "AQ",
	project.StatePost + ">" + project.StateArchived:                 "AQ",
}

// CanTransition: чи може роль виконати перехід from→to.
func CanTransition(role, from, to string) bool {
	l := letter(role)
	return l != 0 && strings.IndexByte(Transitions[from+">"+to], l) >= 0
}

// Content — що ще залежить від ролі.

// CanEditField: чи може роль змінювати текст/докази поля (без урахування стану справи).
// Виконавець — лише призначених йому полів; у стані доопрацювання — лише тих, де є відкриті зауваження.
func CanEditField(role, me, assignee string, state string, hasOpenComments bool) bool {
	switch role {
	case project.RoleAdmin, project.RoleQuality, project.RoleGuarantor:
		return true
	case project.RoleExecutor:
		if !project.SameName(me, assignee) {
			return false
		}
		if state == project.StateRevision && !hasOpenComments {
			return false
		}
		return true
	}
	return false
}
