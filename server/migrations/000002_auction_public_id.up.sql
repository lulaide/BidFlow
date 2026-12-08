ALTER TABLE auctions
    ADD COLUMN public_id CHAR(26) NULL COMMENT '对外公开标识（ULID），避免暴露自增主键' AFTER id;

-- 为已存在的历史测试/演示拍品回填唯一 26 位标识
UPDATE auctions
SET public_id = UPPER(LEFT(REPLACE(UUID(), '-', ''), 26))
WHERE public_id IS NULL;

ALTER TABLE auctions
    MODIFY COLUMN public_id CHAR(26) NOT NULL COMMENT '对外公开标识（ULID），避免暴露自增主键',
    ADD UNIQUE KEY uq_auctions_public_id (public_id);
