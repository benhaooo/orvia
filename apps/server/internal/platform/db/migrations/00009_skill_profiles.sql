-- 技能在前端展示的元信息：中文名称、功能简介、分组与图标及员工常见提问示例。
-- 安装后由模型自动生成（推荐技能自带预设），管理员可后续编辑；生成前为 null。

-- +goose Up
ALTER TABLE skills ADD COLUMN profile jsonb;

-- +goose Down
ALTER TABLE skills DROP COLUMN profile;
