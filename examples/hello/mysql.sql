-- 仅在选择 MySQL 仓储时手动导入目标数据库，应用启动不会执行建表操作。
CREATE TABLE IF NOT EXISTS hello_templates (
    lang VARCHAR(8) NOT NULL COMMENT '语言代码',
    prefix VARCHAR(64) NOT NULL COMMENT '姓名前的问候语',
    default_name VARCHAR(64) NOT NULL COMMENT '未提供姓名时的称呼',
    suffix VARCHAR(16) NOT NULL COMMENT '姓名后的标点',
    PRIMARY KEY (lang)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='问候模板';

-- 重复导入时保留已有模板。
INSERT INTO hello_templates (lang, prefix, default_name, suffix)
VALUES ('zh', '你好，', '世界', '！'), ('en', 'Hello, ', 'World', '!')
ON DUPLICATE KEY UPDATE lang = hello_templates.lang;
