import packageJson from "../../package.json";

const currentYear = new Date().getFullYear();

export const APP_CONFIG = {
  name: "lynol",
  version: packageJson.version,
  copyright: `© ${currentYear} lynol`,
  meta: {
    title: "lynol — 智能安全治理平台",
    description: "集资产管理、安全评估、漏洞治理、修复跟踪与风险分析于一体的智能安全平台。",
  },
};
