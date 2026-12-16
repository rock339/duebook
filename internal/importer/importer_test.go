package importer

import (
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func gbk(t *testing.T, text string) []byte {
	t.Helper()
	out, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(text))
	if err != nil {
		t.Fatalf("encode gbk: %v", err)
	}
	return out
}

const alipayBill = `支付宝交易记录明细查询
账号:test@example.com
起始日期:[2026-12-01 00:00:00]    终止日期:[2026-12-31 23:59:59]
---------------------------------交易记录明细列表------------------------------------
交易时间,交易分类,交易对方,商品说明,收/支,金额,收/付款方式,交易状态,交易订单号,商家订单号,备注
2026-12-01 12:30:00,餐饮美食,某某餐厅,午餐,支出,￥68.00,余额宝,交易成功,20261201001,SH001,
2026-12-02 09:00:00,转账红包,张三,转账,收入,100.00,余额,交易成功,20261202002,,`
const wechatBill = `微信支付账单明细
微信昵称:[测试]
起始时间:[2026-12-01 00:00:00] 终止时间:[2026-12-31 23:59:59]
----------------------微信支付账单明细列表--------------------
交易时间,交易类型,交易对方,商品,收/支,金额(元),支付方式,当前状态,交易单号,商户单号,备注
2026-12-03 08:15:00,商户消费,便利店,早餐,支出,￥12.50,零钱,支付成功,WX001,M001,
2026-12-03 18:00:00,转账,李四,转账,不计收支,50.00,零钱,已转账,WX002,M002,`

func TestParseAlipayGBK(t *testing.T) {
	res, err := Parse(gbk(t, alipayBill), "auto", "CNY", 2, nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if res.Format != "alipay" || res.Encoding != "gb18030" {
		t.Fatalf("format=%s encoding=%s", res.Format, res.Encoding)
	}
	if len(res.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(res.Rows))
	}
	first := res.Rows[0]
	if first.OccurredOn != "2026-12-01" || first.AmountMinor != 6800 || first.Kind != "expense" {
		t.Fatalf("unexpected first row: %+v", first)
	}
	if first.ExternalID != "20261201001" || first.CategoryKey != "food" {
		t.Fatalf("external/category: %+v", first)
	}
	if res.Rows[1].Kind != "income" || res.Rows[1].AmountMinor != 10000 {
		t.Fatalf("income row: %+v", res.Rows[1])
	}
}

func TestParseWeChatSkipsExcluded(t *testing.T) {
	content := append([]byte{0xef, 0xbb, 0xbf}, []byte(wechatBill)...)
	res, err := Parse(content, "auto", "CNY", 2, nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if res.Format != "wechat" {
		t.Fatalf("format = %s", res.Format)
	}
	if len(res.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(res.Rows))
	}
	if res.Rows[0].AmountMinor != 1250 || res.Rows[0].ExternalID != "WX001" {
		t.Fatalf("first row: %+v", res.Rows[0])
	}
	if res.Rows[1].Valid {
		t.Fatal("不计收支 row must be invalid/skipped")
	}
}

func TestParseGenericWithMappingOverride(t *testing.T) {
	content := "发生日,数额,方向,商户\n2026/12/05,\"1,234.50\",支出,某商场\n"
	res, err := Parse([]byte(content), "generic", "CNY", 2, map[string]string{
		"occurred_on": "发生日",
		"amount":      "数额",
		"direction":   "方向",
		"payee":       "商户",
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("rows = %d", len(res.Rows))
	}
	row := res.Rows[0]
	if row.OccurredOn != "2026-12-05" || row.AmountMinor != 123450 || row.Payee != "某商场" {
		t.Fatalf("row: %+v", row)
	}
	if !row.Valid {
		t.Fatalf("row invalid: %s", row.Error)
	}
}

func TestParseRejectsClosedStatus(t *testing.T) {
	content := "日期,金额,收/支,交易对方,状态\n2026-12-06,10.00,支出,某店,交易关闭\n"
	res, err := Parse([]byte(content), "generic", "CNY", 2, nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(res.Rows) != 1 || res.Rows[0].Valid {
		t.Fatalf("closed transaction must be invalid: %+v", res.Rows)
	}
}

func TestAmountParsing(t *testing.T) {
	cases := []struct {
		raw  string
		want int64
	}{
		{"¥1,234.50", 123450},
		{"-20.00", 2000},
		{"1元", 100},
		{"0.005", 1},
	}
	for _, tc := range cases {
		got, _, err := parseAmountMinor(tc.raw, 2)
		if err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		if got != tc.want {
			t.Fatalf("%s -> %d, want %d", tc.raw, got, tc.want)
		}
	}
}
