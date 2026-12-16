// Package importer parses Alipay, WeChat and generic CSV bills.
package importer

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"finance-suite/internal/domain"
)

// Result is a parsed preview.
type Result struct {
	Format   string            `json:"format"`
	Encoding string            `json:"encoding"`
	Headers  []string          `json:"headers"`
	Mapping  map[string]string `json:"mapping"`
	Rows     []Row             `json:"rows"`
	Skipped  int               `json:"skipped"`
}

// Row is one parsed bill line before dedupe.
type Row struct {
	RowNo        int    `json:"row_no"`
	OccurredOn   string `json:"occurred_on"`
	Kind         string `json:"kind"`
	AmountMinor  int64  `json:"amount_minor"`
	CurrencyCode string `json:"currency_code"`
	CategoryKey  string `json:"category_key"`
	Payee        string `json:"payee"`
	Note         string `json:"note"`
	ExternalID   string `json:"external_id"`
	Fingerprint  string `json:"fingerprint"`
	RawJSON      string `json:"raw_json"`
	Valid        bool   `json:"valid"`
	Error        string `json:"error"`
}

var errUnsupported = errors.New("unsupported bill format")

// Parse decodes and parses a bill. format may be auto, alipay, wechat or generic.
func Parse(content []byte, format, currency string, exponent int, override map[string]string) (Result, error) {
	text, encoding, err := decode(content)
	if err != nil {
		return Result{}, err
	}
	if format == "" || format == "auto" {
		format = detectFormat(text)
	}
	records, err := readCSV(text)
	if err != nil {
		return Result{}, err
	}
	if len(records) == 0 {
		return Result{}, fmt.Errorf("%w: empty file", errUnsupported)
	}

	headerAt := findHeader(records)
	if headerAt < 0 {
		return Result{}, fmt.Errorf("%w: header row not found", errUnsupported)
	}
	headers := trimRow(records[headerAt])
	mapping := defaultMapping(format, headers)
	for canonical, column := range override {
		if column == "" {
			delete(mapping, canonical)
			continue
		}
		mapping[canonical] = column
	}
	if mapping["occurred_on"] == "" || mapping["amount"] == "" {
		return Result{}, fmt.Errorf("%w: date and amount columns are required", errUnsupported)
	}
	index := make(map[string]int, len(headers))
	for i, h := range headers {
		index[h] = i
	}

	result := Result{
		Format: format, Encoding: encoding, Headers: headers, Mapping: mapping,
		Rows: make([]Row, 0, len(records)-headerAt),
	}
	for i := headerAt + 1; i < len(records); i++ {
		record := trimRow(records[i])
		if isFooter(record) {
			result.Skipped++
			continue
		}
		row := parseRow(record, index, mapping, currency, exponent, len(result.Rows)+1)
		if row.OccurredOn == "" && row.AmountMinor == 0 && !row.Valid && row.Error == "missing date" {
			// Fully blank line.
			result.Skipped++
			continue
		}
		result.Rows = append(result.Rows, row)
	}
	return result, nil
}

func decode(content []byte) (string, string, error) {
	content = bytes.TrimPrefix(content, []byte{0xef, 0xbb, 0xbf})
	if utf8.Valid(content) {
		return string(content), "utf-8", nil
	}
	decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(content)
	if err != nil {
		return "", "", fmt.Errorf("decode gb18030: %w", err)
	}
	return string(decoded), "gb18030", nil
}

func detectFormat(text string) string {
	switch {
	case strings.Contains(text, "支付宝"):
		return "alipay"
	case strings.Contains(text, "微信支付"):
		return "wechat"
	default:
		return "generic"
	}
}

func readCSV(text string) ([][]string, error) {
	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parse csv: %w", err)
	}
	return records, nil
}

func findHeader(records [][]string) int {
	for i, record := range records {
		if i > 40 {
			break
		}
		line := strings.Join(record, ",")
		if strings.Contains(line, "交易时间") && strings.Contains(line, "金额") &&
			strings.Contains(line, "收/支") {
			return i
		}
	}
	// Generic CSV: first row with at least two non-empty cells.
	for i, record := range records {
		nonEmpty := 0
		for _, cell := range record {
			if strings.TrimSpace(cell) != "" {
				nonEmpty++
			}
		}
		if nonEmpty >= 2 {
			return i
		}
	}
	return -1
}

func defaultMapping(format string, headers []string) map[string]string {
	pick := func(names ...string) string {
		for _, name := range names {
			for _, h := range headers {
				if strings.TrimSpace(h) == name {
					return h
				}
			}
		}
		return ""
	}
	switch format {
	case "alipay":
		return compact(map[string]string{
			"occurred_on": pick("交易时间"),
			"category":    pick("交易分类"),
			"payee":       pick("交易对方"),
			"note":        pick("商品说明", "商品名称"),
			"direction":   pick("收/支"),
			"amount":      pick("金额"),
			"external_id": pick("交易订单号"),
			"status":      pick("交易状态"),
		})
	case "wechat":
		return compact(map[string]string{
			"occurred_on": pick("交易时间"),
			"category":    pick("交易类型"),
			"payee":       pick("交易对方"),
			"note":        pick("商品"),
			"direction":   pick("收/支"),
			"amount":      pick("金额(元)", "金额"),
			"external_id": pick("交易单号"),
			"status":      pick("当前状态"),
		})
	default:
		return compact(map[string]string{
			"occurred_on": pick("日期", "交易时间", "时间", "date"),
			"amount":      pick("金额", "金额(元)", "amount"),
			"kind":        pick("类型", "收支", "收/支", "kind"),
			"payee":       pick("交易对方", "商家", "对方", "商户", "payee"),
			"note":        pick("备注", "商品", "说明", "note"),
			"external_id": pick("交易单号", "订单号", "交易订单号"),
			"status":      pick("状态", "status"),
			"category":    pick("分类", "category"),
		})
	}
}

func compact(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

func parseRow(record []string, index map[string]int, mapping map[string]string, currency string, exponent, rowNo int) Row {
	get := func(field string) string {
		col, ok := mapping[field]
		if !ok {
			return ""
		}
		i, ok := index[col]
		if !ok || i >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[i])
	}

	row := Row{RowNo: rowNo, CurrencyCode: currency, Valid: true}
	raw := make(map[string]string, len(mapping))
	for canonical := range mapping {
		raw[canonical] = get(canonical)
	}
	rawJSON, _ := json.Marshal(raw)
	row.RawJSON = string(rawJSON)
	row.Payee = get("payee")
	row.Note = get("note")
	row.ExternalID = cleanExternalID(get("external_id"))

	date, err := parseDate(get("occurred_on"))
	if err != nil {
		row.Valid = false
		row.Error = "missing date"
		if get("occurred_on") != "" {
			row.Error = "invalid date"
		}
		return row
	}
	row.OccurredOn = date

	amountRaw := get("amount")
	if amountRaw == "" {
		row.Valid = false
		row.Error = "missing amount"
		return row
	}
	amount, negative, err := parseAmountMinor(amountRaw, exponent)
	if err != nil {
		row.Valid = false
		row.Error = "invalid amount"
		return row
	}
	if amount == 0 {
		row.Valid = false
		row.Error = "amount must be positive"
		return row
	}
	row.AmountMinor = amount

	direction := get("direction")
	kind := strings.TrimSpace(get("kind"))
	switch {
	case strings.Contains(direction, "不计"):
		row.Valid = false
		row.Error = "excluded by bill (不计收支)"
		return row
	case strings.Contains(direction, "收入") || kind == "income" || kind == "收入":
		row.Kind = "income"
	case strings.Contains(direction, "支出") || kind == "expense" || kind == "支出":
		row.Kind = "expense"
	case negative:
		row.Kind = "expense"
	default:
		row.Kind = "expense"
	}

	status := get("status")
	if badStatus(status) {
		row.Valid = false
		row.Error = "status: " + status
		return row
	}
	if strings.Contains(status, "退款") {
		row.Kind = "income"
	}
	row.CategoryKey = suggestCategory(row.Kind, row.Payee, row.Note, get("category"))
	row.Fingerprint = fingerprint(row.OccurredOn, row.Kind, row.AmountMinor, row.Payee)
	return row
}

func trimRow(record []string) []string {
	out := make([]string, len(record))
	for i, cell := range record {
		out[i] = strings.TrimSpace(strings.TrimPrefix(cell, "\ufeff"))
	}
	return out
}

func isFooter(record []string) bool {
	line := strings.Join(record, "")
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "---") {
		return true
	}
	for _, keyword := range []string{"合计", "总计", "已全部展示", "导出时间", "账单明细"} {
		if strings.HasPrefix(trimmed, keyword) {
			return true
		}
	}
	return false
}

func parseDate(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", errors.New("empty date")
	}
	layouts := []string{
		"2006-01-02 15:04:05", "2006/01/02 15:04:05",
		"2006-01-02 15:04", "2006/01/02 15:04",
		"2006-01-02", "2006/01/02", "2006年01月02日",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, value); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return "", fmt.Errorf("invalid date %q", raw)
}

func parseAmountMinor(raw string, exponent int) (int64, bool, error) {
	value := strings.TrimSpace(raw)
	value = strings.ReplaceAll(value, ",", "")
	value = strings.ReplaceAll(value, "¥", "")
	value = strings.ReplaceAll(value, "￥", "")
	value = strings.ReplaceAll(value, "元", "")
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false, errors.New("empty amount")
	}
	negative := strings.HasPrefix(value, "-")
	value = strings.TrimPrefix(value, "-")
	rat, ok := new(big.Rat).SetString(value)
	if !ok || rat.Sign() < 0 {
		return 0, false, fmt.Errorf("invalid amount %q", raw)
	}
	rat.Mul(rat, new(big.Rat).SetInt(pow10(exponent)))
	num := new(big.Int).Set(rat.Num())
	den := new(big.Int).Set(rat.Denom())
	q, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	rem.Lsh(rem, 1)
	if rem.Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() {
		return 0, false, errors.New("amount overflow")
	}
	return q.Int64(), negative, nil
}

func pow10(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

func badStatus(status string) bool {
	for _, word := range []string{"关闭", "失败", "取消", "已撤销"} {
		if strings.Contains(status, word) {
			return true
		}
	}
	return false
}

func cleanExternalID(raw string) string {
	value := strings.TrimSpace(raw)
	value = strings.TrimPrefix(value, "'")
	value = strings.ReplaceAll(value, "\t", "")
	return value
}

func fingerprint(date, kind string, amount int64, payee string) string {
	normalized := strings.ToLower(strings.Join(strings.Fields(payee), ""))
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%d|%s", date, kind, amount, normalized)))
	return hex.EncodeToString(sum[:16])
}

var categoryRules = []struct {
	key   string
	words []string
}{
	{domain.CategoryKeySubscription, []string{"订阅", "会员", "icloud", "apple music", "netflix", "spotify", "爱奇艺", "腾讯视频", "qq音乐", "网易云"}},
	{domain.CategoryKeyFood, []string{"餐", "饭", "美团", "饿了么", "咖啡", "奶茶", "星巴克", "麦当劳", "肯德基", "超市食品"}},
	{domain.CategoryKeyTransport, []string{"地铁", "公交", "滴滴", "打车", "高铁", "火车", "机票", "加油", "停车", "出租"}},
	{domain.CategoryKeyHome, []string{"房租", "物业", "水费", "电费", "燃气", "宽带"}},
	{domain.CategoryKeyShopping, []string{"淘宝", "天猫", "京东", "拼多多", "便利店", "商城", "购物"}},
	{domain.CategoryKeyFun, []string{"电影", "游戏", "演出", "ktv", "娱乐"}},
	{domain.CategoryKeyHealth, []string{"医院", "药", "诊所", "体检"}},
}

// suggestCategory returns a semantic category key (see domain.CategoryKey*).
// The store resolves the key to a category ID inside the target ledger; the
// importer must never emit a concrete category ID.
func suggestCategory(kind, payee, note, billCategory string) string {
	if kind == "income" {
		text := strings.ToLower(payee + " " + note + " " + billCategory)
		if strings.Contains(text, "工资") || strings.Contains(text, "薪") {
			return domain.CategoryKeySalary
		}
		return domain.CategoryKeyOtherIncome
	}
	text := strings.ToLower(payee + " " + note + " " + billCategory)
	for _, rule := range categoryRules {
		for _, word := range rule.words {
			if strings.Contains(text, word) {
				return rule.key
			}
		}
	}
	return domain.CategoryKeyOther
}
