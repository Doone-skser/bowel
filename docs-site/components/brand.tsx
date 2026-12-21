'use client';
import type { ComponentProps } from 'react';

/**
 * The top bar's title, a plain link home: the landing page is not part of
 * this app, so Next must not prefetch it as a route.
 */
function Brand({ home, href: _, ...props }: ComponentProps<'a'> & { home: string }) {
  return (
    <a {...props} href={home}>
      <img src="/icon.png" alt="" width={24} height={24} className="rounded-md" />
      <span className="font-semibold tracking-tight">bowel</span>
    </a>
  );
}

export const BrandZh = (props: ComponentProps<'a'>) => <Brand {...props} home="/" />;
export const BrandEn = (props: ComponentProps<'a'>) => <Brand {...props} home="/" />;
