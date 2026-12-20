'use client';

import Link from 'next/link';
import { Search, X } from 'lucide-react';
import { type ReactNode, useEffect, useRef, useState } from 'react';
import { withPublicPath } from '@/shared/paths/public-path';

const isStaticDemo = process.env.NEXT_PUBLIC_STATIC_DEMO === 'true';

function staticNavigationHref(path: string) {
  const href = withPublicPath(path);
  return isStaticDemo ? `${href}#skip-opening` : href;
}

export default function SiteNav({
  current,
  searchValue = '',
  onSearchChange,
  onSearchSubmit,
  searchHint,
  searchBusy,
  onComposing,
  children,
}: {
  current: 'featured' | 'gallery';
  searchValue?: string;
  searchHint?: string;
  searchBusy?: boolean;
  onComposing?: (active: boolean) => void;
  onSearchSubmit?: () => void;
  onSearchChange?: (value: string) => void;
  children?: ReactNode;
}) {
  const [searchOpen, setSearchOpen] = useState(false);
  const searchInputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (searchOpen) searchInputRef.current?.focus();
  }, [searchOpen]);

  const closeSearch = () => {
    onComposing?.(false);
    onSearchChange?.('');
    setSearchOpen(false);
  };

  const submit = () => {
    if (!searchValue.trim() || searchBusy || !onSearchSubmit) return;
    searchInputRef.current?.blur();
    onSearchSubmit();
  };

  return (
    <nav data-search-open={searchOpen} className="site-nav" aria-label="页面导航">
      {children}
      <div className="site-nav__links">
        {isStaticDemo ? (
          <a
            href={staticNavigationHref('/')}
            aria-current={current === 'featured' ? 'page' : undefined}
          >
            推荐
          </a>
        ) : (
          <Link
            href={withPublicPath('/')}
            aria-current={current === 'featured' ? 'page' : undefined}
          >
            推荐
          </Link>
        )}
        {isStaticDemo ? (
          <a
            href={staticNavigationHref('/gallery')}
            aria-current={current === 'gallery' ? 'page' : undefined}
          >
            画廊
          </a>
        ) : (
          <Link
            href={withPublicPath('/gallery')}
            aria-current={current === 'gallery' ? 'page' : undefined}
          >
            画廊
          </Link>
        )}
      </div>
      {current === 'gallery' && onSearchChange && (
        <div className="site-nav__search" data-open={searchOpen}>
          <input
            ref={searchInputRef}
            type="search"
            enterKeyHint="search"
            value={searchValue}
            tabIndex={searchOpen ? 0 : -1}
            aria-label="搜索作品"
            aria-hidden={!searchOpen}
            placeholder={onSearchSubmit ? '描述想看的画面' : '搜索作品'}
            onCompositionStart={() => onComposing?.(true)}
            onCompositionEnd={() => onComposing?.(false)}
            onChange={(event) => onSearchChange(event.target.value)}
            onKeyDown={(event) => {
              if (event.nativeEvent.isComposing) return;
              if (event.key === 'Enter' && !event.repeat && onSearchSubmit) {
                event.preventDefault();
                submit();
              }
              if (event.key === 'Escape') closeSearch();
            }}
          />
          {searchOpen && onSearchSubmit && (
            <button type="button" className="site-nav__ai" disabled={!searchValue.trim() || searchBusy}
              onClick={submit} aria-label="AI 搜索">
              ↵ AI 搜索
            </button>
          )}
          {searchOpen && searchHint && <output className="site-nav__hint">{searchHint}</output>}
          <button
            type="button"
            aria-label={searchOpen ? '关闭搜索' : '搜索作品'}
            aria-expanded={searchOpen}
            onClick={() => (searchOpen ? closeSearch() : setSearchOpen(true))}
          >
            {searchOpen ? (
              <X aria-hidden="true" />
            ) : (
              <Search aria-hidden="true" />
            )}
          </button>
        </div>
      )}
    </nav>
  );
}
