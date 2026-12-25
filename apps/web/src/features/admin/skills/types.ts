export interface Skill {
  id: string;
  name: string;
  description: string;
  license: string;
  /** 来源：github | upload */
  source: string;
  sourceUrl: string;
  path: string;
  ref: string;
  size: number;
  files: number;
  enabled: boolean;
  updatedAt?: string;
  /** 名片；还没生成时为 null。 */
  profile: SkillProfile | null;
  agents: number;
  uses: number;
}

export interface SkillProfile {
  title: string;
  summary: string;
  details: string;
  /** 分类：docs | data | design | writing | research | dev | other */
  category: string;
  icon: string;
  examples: string[];
}

export interface SkillDetail extends Skill {
  readme: string;
  fileList: { path: string; size: number }[];
  /** 开启了电脑能力的智能体列表；`all` 为 true 表示可使用所有已启用技能。 */
  agentList: { id: string; name: string; on: boolean; all: boolean }[];
  recent: {
    runId: string;
    conversationId: string;
    title: string;
    user: string;
    agent: string;
    at: string;
  }[];
}

export interface SkillFileContent {
  path: string;
  size: number;
  /** 二进制文件或体积过大时为空字符串。 */
  text: string;
  binary: boolean;
}

export interface FoundSkill {
  name: string;
  description: string;
  license: string;
  path: string;
  files: number;
  size: number;
  installed: boolean;
}

export interface RecommendedSkill {
  source: string;
  name: string;
  license: string;
  profile: SkillProfile;
  essential: boolean;
  installed: boolean;
}
