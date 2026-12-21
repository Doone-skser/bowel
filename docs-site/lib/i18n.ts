import { defineI18n } from 'fumadocs-core/i18n';

export const SITE = 'https://bowel.dev';
export const REPO = 'https://github.com/21stware/bowel';

export type Lang = 'zh' | 'en';

/** Chinese at /docs/, English at /en/docs/, as the landing page has them at / and /en/. */
export const i18n = defineI18n<Lang>({
  languages: ['zh', 'en'],
  defaultLanguage: 'zh',
  hideLocale: 'default-locale',
  fallbackLanguage: null,
});

export const LANGS = {
  zh: { suffix: '.zh-CN.md', prefix: '/docs/', html: 'zh-CN', og: 'zh_CN', name: '简体中文', home: '/' },
  en: { suffix: '.md', prefix: '/en/docs/', html: 'en', og: 'en_US', name: 'English', home: '/' },
} as const;

export const other = (lang: Lang): Lang => (lang === 'zh' ? 'en' : 'zh');

export function url(slug: string, lang: Lang): string {
  return LANGS[lang].prefix + (slug ? slug + '/' : '');
}

export const WORDS = {
  zh: {
    docs: '文档',
    download: '下载',
    skins: '皮肤库',
    source: '在 GitHub 上查看和修改这一页',
    only: '这一页目前只有英文。',
    suffix: 'bowel 文档',
    tag: 'EN',
    search: '搜索文档',
  },
  en: {
    docs: 'Docs',
    download: 'Download',
    skins: 'Skin gallery',
    source: 'View and edit this page on GitHub',
    only: 'This page is only in Chinese for now.',
    suffix: 'bowel docs',
    tag: '中文',
    search: 'Search docs',
  },
} as const;
