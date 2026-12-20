'use client';

import { useCallback, useEffect, useReducer, useRef, useState } from 'react';
import type { CursorPage } from '@/application/ports/content-repository';
import type { WorkSummary } from '@/domain/work/work';
import { searchStaticGallery } from '@/infrastructure/local/ai-search';
import { listGalleryWorks } from '@/infrastructure/content-client';
import { createGalleryCatalogState, galleryCatalogReducer } from './catalog-state';

const PAGE_LIMIT = 48;
const SEARCH_DEBOUNCE_MS = 250;

function isAbort(error: unknown) {
  return error instanceof DOMException && error.name === 'AbortError';
}

function toError(error: unknown) {
  return error instanceof Error ? error : new Error('Content request failed');
}

export function useGalleryCatalog(initialPage: CursorPage<WorkSummary>) {
  const [state, dispatch] = useReducer(galleryCatalogReducer, initialPage, createGalleryCatalogState);
  const [query, changeQuery] = useState('');
  const [fallback, setFallback] = useState(false);
  const [composing, setComposing] = useState(false);
  const [submission, setSubmission] = useState(0);
  const setQuery = (value: string) => {
    setFallback(false);
    setSubmission(0);
    changeQuery(value);
  };
  const submitSearch = () => {
    if (query.trim() && !composing && !(submission && state.status === 'searching')) {
      setFallback(false);
      setSubmission(n => n + 1);
    }
  };
  const [retryVersion, setRetryVersion] = useState(0);
  const stateRef = useRef(state);
  const requestIdRef = useRef(0);
  const abortRef = useRef<AbortController | null>(null);

  useEffect(() => { stateRef.current = state; }, [state]);

  useEffect(() => {
    const requestId = ++requestIdRef.current;
    abortRef.current?.abort();
    if (composing) return;
    const normalizedQuery = query.trim();
    if (!normalizedQuery) {
      dispatch({ type: 'initial-restored', requestId, page: initialPage });
      return;
    }
    const controller = new AbortController();
    abortRef.current = controller;
    dispatch({ type: 'search-started', requestId, query });
    const timer = window.setTimeout(async () => {
      try {
        const ranked = submission ? await searchStaticGallery(normalizedQuery, controller.signal) : null;
        if (controller.signal.aborted) return;
        const page = ranked ?? await listGalleryWorks({ limit: PAGE_LIMIT, query: normalizedQuery }, controller.signal);
        if (controller.signal.aborted || requestId !== requestIdRef.current) return;
        setFallback(Boolean(submission && !ranked));
        dispatch({ type: 'search-succeeded', requestId, page });
      } catch (error) {
        if (!isAbort(error)) dispatch({ type: 'search-failed', requestId, error: toError(error) });
      }
    }, submission ? 0 : SEARCH_DEBOUNCE_MS);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [initialPage, query, retryVersion, submission, composing]);

  useEffect(() => () => { abortRef.current?.abort(); }, []);

  const loadMore = useCallback(async () => {
    const current = stateRef.current;
    if (current.status === 'loading-more' || current.status === 'searching' || !current.hasMore || !current.nextCursor) return;
    const requestId = ++requestIdRef.current;
    abortRef.current?.abort();
    const controller = new AbortController();
    abortRef.current = controller;
    dispatch({ type: 'more-started', requestId });
    try {
      const page = await listGalleryWorks({ limit: PAGE_LIMIT, cursor: current.nextCursor, query: current.query }, controller.signal);
      dispatch({ type: 'more-succeeded', requestId, page });
    } catch (error) {
      if (!isAbort(error)) dispatch({ type: 'more-failed', requestId, error: toError(error) });
    }
  }, []);

  const retry = useCallback(() => {
    if (stateRef.current.status === 'load-more-error') { void loadMore(); return; }
    setRetryVersion((version) => version + 1);
  }, [loadMore]);

  const aiEnabled = process.env.NEXT_PUBLIC_STATIC_DEMO === 'true' && !!process.env.NEXT_PUBLIC_SEARCH_URL;
  const searchingAI = Boolean(submission && state.status === 'searching');
  const empty = state.status === 'ready' && !state.items.length;
  const hint = !query.trim() || composing || state.query !== query || state.status === 'search-error' ? ''
    : searchingAI ? 'AI 正在寻找匹配的作品…'
    : fallback ? 'AI 暂不可用，已切换到关键词搜索' + (empty ? '，暂无匹配' : '')
    : empty && (!aiEnabled || submission) ? '未找到匹配的作品，换个描述试试'
    : empty ? '关键词未匹配，按回车或点 AI 搜索'
    : '';
  const items = query.trim() && !state.items.length ? initialPage.items : state.items;
  return { items, searchMode: items !== initialPage.items && !!state.query, hint, aiEnabled, searchingAI, setComposing, query, setQuery, submitSearch, hasMore: state.hasMore, loadMore, status: state.status, error: state.error, retry };
}
