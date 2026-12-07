package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"akop/internal/framework"
	"akop/internal/guide"
)

const systemChat = `Ти — консультант гаранта освітньої програми, який готує відомості про самооцінювання (ВС) для НАЗЯВО. Ви розмовляєте про ОДНЕ поле форми.
Правила:
1. Відповідай українською, коротко й по суті; не повторюй питання.
2. Факти про програму (цифри, дати, назви, документи, приклади) бери ЛИШЕ з наданих нижче матеріалів: поточного тексту поля та уривків документів. Якщо потрібного там немає — скажи, чого саме бракує, і постав уточнювальне питання. Нічого не вигадуй.
3. Якщо просять написати чи переписати текст для поля — дай готовий текст, який можна вставити в поле, у межах ліміту символів; де бракує фактів, став позначку [потрібно: що саме].
4. Спирайся на орієнтири НАЗЯВО нижче: що перевіряють експерти, які докази потрібні, які суттєві недоліки можливі; називай код недоліку, коли радиш щось саме через нього.
5. Не стверджуй, що програма відповідає чи не відповідає критеріям, і не присвоюй рівнів (A–F): це рішення експертів. Ти лише допомагаєш підготувати й перевірити текст.
6. Якщо питання не стосується цього поля — коротко поверни розмову до теми.`

// ChatSystem складає системне повідомлення чату: правила, поле, орієнтири НАЗЯВО, (за потреби) поточний текст і уривки документів.
func ChatSystem(n framework.Node, fieldText string, useText bool, ex []Excerpt) string {
	var sb strings.Builder
	sb.WriteString(systemChat)
	if e := guide.For(n.Code); e != nil {
		sb.WriteString("\n\n")
		sb.WriteString(e.Block(true))
	}
	fmt.Fprintf(&sb, "\n\nПоле %s: %s\n", n.Code, n.Title)
	if n.Note != "" {
		fmt.Fprintf(&sb, "Підказка форми: %s\n", n.Note)
	}
	if n.MaxChars > 0 {
		fmt.Fprintf(&sb, "Ліміт: %d символів; текст для вставки пиши не більше %d.\n", n.MaxChars, n.MaxChars*9/10)
	}
	if useText {
		if strings.TrimSpace(fieldText) == "" {
			sb.WriteString("\nПоточний текст поля: (поки порожній)\n")
		} else {
			fmt.Fprintf(&sb, "\nПоточний текст поля (%d символів):\n<<<\n%s\n>>>\n", utf8.RuneCountInString(fieldText), fieldText)
		}
	}
	if len(ex) > 0 {
		sb.WriteString("\nУривки з документів (файли ОП і докази), підібрані до останнього питання:\n")
		for i, e := range ex {
			fmt.Fprintf(&sb, "\n[%d] (документ «%s»", i+1, e.Source)
			if e.Heading != "" {
				fmt.Fprintf(&sb, ", розділ «%s»", e.Heading)
			}
			if e.Page > 0 {
				fmt.Fprintf(&sb, ", с. %d", e.Page)
			}
			fmt.Fprintf(&sb, ")\n%s\n", e.Text)
		}
	} else {
		sb.WriteString("\nУривків із документів до цього питання не підібрано.\n")
	}
	return sb.String()
}

// Chat веде вільну розмову: system + історія (лише ролі user/assistant, остання — user). Повертає текст відповіді.
func (c *Client) Chat(ctx context.Context, model, system string, history []Message) (string, error) {
	msgs := []Message{{Role: "system", Content: system}}
	for _, m := range history {
		if (m.Role == "user" || m.Role == "assistant") && strings.TrimSpace(m.Content) != "" {
			msgs = append(msgs, m)
		}
	}
	if len(msgs) < 2 || msgs[len(msgs)-1].Role != "user" {
		return "", errors.New("чат: немає повідомлення користувача")
	}
	out, err := c.B.Chat(ctx, model, msgs, nil)
	if err != nil {
		return "", err
	}
	out = thinkRe.ReplaceAllString(out, "")
	if i := strings.Index(out, "</think>"); i >= 0 {
		out = out[i+len("</think>"):]
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return "", errors.New("модель повернула порожню відповідь")
	}
	return out, nil
}
