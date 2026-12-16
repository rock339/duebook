-- P6: semantic category keys so imports can resolve categories per ledger
-- instead of hard-coding the legacy seed IDs (cat_food, cat_salary, ...).

ALTER TABLE categories ADD COLUMN system_key TEXT NOT NULL DEFAULT '';

UPDATE categories SET system_key = CASE name
    WHEN '餐饮' THEN 'food'
    WHEN '交通' THEN 'transport'
    WHEN '购物' THEN 'shopping'
    WHEN '居住' THEN 'home'
    WHEN '娱乐' THEN 'fun'
    WHEN '订阅服务' THEN 'subscription'
    WHEN '医疗' THEN 'health'
    WHEN '其他' THEN 'other'
    WHEN '工资' THEN 'salary'
    WHEN '奖金' THEN 'bonus'
    WHEN '其他收入' THEN 'other_income'
    ELSE ''
END
WHERE system_key = '' AND (
    (kind = 'expense' AND name IN ('餐饮','交通','购物','居住','娱乐','订阅服务','医疗','其他'))
    OR (kind = 'income' AND name IN ('工资','奖金','其他收入'))
);

CREATE INDEX ix_categories_system_key ON categories(ledger_id, system_key);
