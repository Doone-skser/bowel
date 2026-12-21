import type { ReactNode } from 'react';
import { DocsLayout } from 'fumadocs-ui/layouts/docs';
import { LANGS, REPO, WORDS, type Lang } from '@/lib/i18n';
import { tree } from '@/lib/tree';
import { BrandEn, BrandZh } from './brand';

/** The sidebar and top bar, linking back to the landing page as its own nav does. */
export async function Layout({ lang, children }: { lang: Lang; children: ReactNode }) {
  const home = LANGS[lang].home;
  return (
    <DocsLayout
      tree={await tree(lang)}
      githubUrl={REPO}
      nav={{
        title: lang === 'zh' ? BrandZh : BrandEn,
      }}
      links={[
        { text: WORDS[lang].skins, url: home + 'skins/', external: true },
        { text: WORDS[lang].download, url: home + 'download/', external: true },
      ]}
    >
      {children}
    </DocsLayout>
  );
}
