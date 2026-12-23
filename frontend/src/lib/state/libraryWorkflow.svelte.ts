import { browser } from '$app/environment';
import { writable } from 'svelte/store';
import { ApiClient, ApiError } from '$lib/api/client';
import { useOpaqueURLState } from '$lib/api/privacy';
import { authState } from '$lib/stores/auth';
import type { FileItem } from '$lib/api/types';
import type { FileSort, SortOrder } from '$lib/queries/files';
import {
  appRouteFromPath,
  defaultLibraryURLState,
  libraryURLStateFromSearch,
  pathForAppRoute,
  searchForLibraryURLState,
  type AppRoute
} from '$lib/utils/appRoute';
import { isEditableShortcutTarget, matchesShortcut } from '$lib/utils/keyboard';
import { replaceSidebarKind } from '$lib/utils/sidebarKinds';
import { appendQueryTerm } from '$lib/search/tokens';
import { advanceViewerWindow, windowNeighbor, type ViewerWindow } from '$lib/utils/viewerWindow';
import { onNavigationInvalidated } from '$lib/utils/navigationInvalidation';
import { clearViewerPreloadCache } from '$lib/utils/viewerPreload';
import {
  applySelectionMembership,
  applySelectionSnapshot,
  emptySelection,
  failSelectionSnapshot,
  selectAllMatching,
  selectionActive,
  selectionCount,
  selectionError,
  selectionHas,
  selectionPending,
  selectionRequestID,
  selectionSnapshotID,
  selectionUnknownIDs,
  setSelectionRange,
  toggleSelection,
  type LibrarySelection
} from '$lib/state/selection';

export function createLibraryWorkflow(
  initialRoute: AppRoute = browser ? appRouteFromPath(window.location.pathname) : 'library',
  initialPaginationEnabled = false
) {
  const opaqueURLState = browser && useOpaqueURLState();
  const initialOpaqueToken = opaqueURLState && initialRoute === 'library'
    ? (new URLSearchParams(window.location.search).get('state')?.trim() ?? '')
    : '';
  const initialLibraryState = browser && initialRoute === 'library' && !initialOpaqueToken
    ? libraryURLStateFromSearch(window.location.search)
    : defaultLibraryURLState;
  const initialQuery = initialLibraryState.kind
    ? replaceSidebarKind(initialLibraryState.query, `type:${initialLibraryState.kind}`)
    : initialLibraryState.query;
  const searchDraft = writable(initialQuery);
  const submittedSearch = writable(initialQuery);
  const suggestionSearch = writable(initialQuery);
  let submittedQuery = $state(initialQuery);
  let route: AppRoute = $state(initialRoute);
  let activeKind = $state('');
  let sort: FileSort = $state(initialLibraryState.sort);
  let order: SortOrder = $state(initialLibraryState.order);
  let page = $state(initialLibraryState.page);
  let transportPage = $state(initialPaginationEnabled || initialLibraryState.fileID ? initialLibraryState.page : 1);
  let paginationEnabled = $state(initialPaginationEnabled);
  let selection: LibrarySelection = $state(emptySelection());
  let selectionAnchorID = $state('');
  let selectionGeneration = 0;
  let activeFile = $state<FileItem | null>(null);
  let pendingPreviewID = $state(initialLibraryState.fileID);
  let navigationWindow = $state<ViewerWindow<FileItem> | null>(null);
  // Direction of the latest file-to-file step, whatever input caused it (the
  // global arrow-key handler bypasses the viewer's own controls).
  let moveDirection = $state<-1 | 1>(1);
  let navigationError = $state('');
  let navigationRetry = $state(0);
  let recoveryCandidate: FileItem | null = null;
  let navigationGeneration = 0;
  let navigationQueue: Promise<void> = Promise.resolve();
  let pendingWindowRequest: { key: string; promise: Promise<ViewerWindow<FileItem>> } | null = null;
  const navigationCount = 5;

  let searchDebounce: ReturnType<typeof setTimeout> | undefined;
  let historyGeneration = 0;
  let restoreGeneration = 0;
  let restoredStateKey = opaqueURLState && !window.location.search ? stateKey(initialLibraryState) : '';
  let initialOpaqueRestorePending = $state(Boolean(initialOpaqueToken));

  function navigationContext() { return JSON.stringify([submittedQuery.trim(), sort, order]); }

  function invalidateNavigation(preserveCandidate = false) {
    const currentWindow = navigationWindow;
    recoveryCandidate = preserveCandidate
      ? (currentWindow && currentWindow.anchor === activeFile?.id
        ? currentWindow.before[0] ?? currentWindow.after[0] ?? recoveryCandidate
        : recoveryCandidate)
      : null;
    navigationGeneration++;
    // Do not make new user input wait for an obsolete slow network request.
    navigationQueue = Promise.resolve();
    navigationWindow = null;
    pendingWindowRequest = null;
    navigationError = '';
  }

  // All requests are anchored to a real file in the server-side filtered set.
  // Refills do not hide a usable window. A late response never overwrites a
  // newer selection, search context, or mutation generation.
  function requestNavigationWindow(file: FileItem, force = false): Promise<ViewerWindow<FileItem>> {
    const context = navigationContext();
    if (!force && navigationWindow?.anchor === file.id && navigationWindow.context === context) {
      return Promise.resolve(navigationWindow);
    }
    const key = `${context}|${file.id}`;
    if (pendingWindowRequest?.key === key) return pendingWindowRequest.promise;
    const generation = navigationGeneration;
    const promise = new ApiClient().filesAround(file.id, submittedQuery.trim(), sort, order, navigationCount).then((result) => {
      const window: ViewerWindow<FileItem> = { anchor: file.id, context, complete: result.before.length < navigationCount && result.after.length < navigationCount, ...result };
      if (generation === navigationGeneration && activeFile?.id === file.id && navigationContext() === context) {
        navigationWindow = window;
        navigationError = '';
      }
      return window;
    });
    pendingWindowRequest = { key, promise };
    void promise.finally(() => {
      if (pendingWindowRequest?.promise === promise) pendingWindowRequest = null;
    }).catch(() => undefined);
    return promise;
  }

  function fetchNavigationWindow(file: FileItem) { return requestNavigationWindow(file); }

  // Without an answer from the server, this is about the connection and not the file.
  function reportNavigationError(error: unknown, generation: number) {
    if (error instanceof ApiError) {
      navigationError = error.message;
      return;
    }
    navigationError = 'no connection to the server.';
    setTimeout(() => { if (generation === navigationGeneration && activeFile) navigationRetry++; }, 3000);
  }

  // Replenish before a boundary, keeping the previous buffer navigable.
  function replenishNavigationWindow() {
    const file = activeFile;
    if (!file || !navigationWindow || navigationWindow.anchor !== file.id || navigationWindow.complete) return;
    if (navigationWindow.before.length > 2 && navigationWindow.after.length > 2) return;
    void requestNavigationWindow(file, true).catch(() => undefined);
  }

  $effect(() => onNavigationInvalidated(() => invalidateNavigation(true)));

  let previousNavigationContext = navigationContext();
  $effect(() => {
    const context = navigationContext();
    if (context !== previousNavigationContext) {
      previousNavigationContext = context;
      invalidateNavigation();
    }
  });

  $effect(() => {
    navigationRetry;
    const file = activeFile;
    const context = navigationContext();
    if (!browser || !file || route !== 'library') return;
    if (navigationWindow?.anchor === file.id && navigationWindow.context === context) return;
    const generation = navigationGeneration;
    void fetchNavigationWindow(file).catch(async (error) => {
      if (generation !== navigationGeneration || activeFile?.id !== file.id || navigationContext() !== context) return;
      if (error instanceof ApiError && error.status === 404) {
        try { await recoverMissingAnchor(-1, context, generation); }
        catch (recoveryError) { navigationError = String(recoveryError); }
      } else reportNavigationError(error, generation);
    });
  });

  function setSubmittedSearch(value: string) {
    submittedQuery = value;
    submittedSearch.set(value);
  }

  function normalizePage(value: number) {
    return Number.isSafeInteger(value) && value > 0 ? value : 1;
  }

  function stateKey(state: typeof defaultLibraryURLState) { return JSON.stringify(state); }

  function currentHistoryState() {
    return {
      query: submittedQuery,
      kind: '',
      sort,
      order,
      fileID: pendingPreviewID,
      page: paginationEnabled || pendingPreviewID ? page : 1
    };
  }

  function applyRestoredLibraryState(nextLibraryState: typeof defaultLibraryURLState) {
    restoredStateKey = stateKey({ ...nextLibraryState, page: paginationEnabled || nextLibraryState.fileID ? normalizePage(nextLibraryState.page) : 1 });
    const restoredQuery = nextLibraryState.kind ? replaceSidebarKind(nextLibraryState.query, `type:${nextLibraryState.kind}`) : nextLibraryState.query;
    activeKind = '';
    sort = nextLibraryState.sort;
    order = nextLibraryState.order;
    page = normalizePage(nextLibraryState.page);
    transportPage = paginationEnabled || nextLibraryState.fileID ? page : 1;
    pendingPreviewID = nextLibraryState.fileID;
    searchDraft.set(restoredQuery);
    suggestionSearch.set(restoredQuery);
    setSubmittedSearch(restoredQuery);
    activeFile = null;
    invalidateNavigation();
    selection = emptySelection();
    selectionAnchorID = '';
  }

  async function resolveOpaqueState(token: string, signal?: AbortSignal) {
    return new ApiClient(get(authState).csrfToken).resolveURLState(token, signal);
  }

  $effect(() => {
    if (!browser || !initialOpaqueRestorePending || !initialOpaqueToken) return;
    const controller = new AbortController();
    resolveOpaqueState(initialOpaqueToken, controller.signal).then((state) => {
      if (controller.signal.aborted) return;
      applyRestoredLibraryState(state);
      initialOpaqueRestorePending = false;
    }).catch((error) => {
      if (controller.signal.aborted) return;
      console.warn('Unable to restore protected library URL state', error);
      restoredStateKey = stateKey(defaultLibraryURLState);
      window.history.replaceState(null, '', pathForAppRoute('library'));
      initialOpaqueRestorePending = false;
    });
    return () => controller.abort();
  });

  // Keep top-level navigation, durable library controls, the selected page, and
  // the active preview in one browser-history policy. Protected mode seals the
  // entire library state server-side before it enters the address bar.
  $effect(() => {
    if (!browser || initialOpaqueRestorePending) return;
    const pathname = pathForAppRoute(route);
    const generation = ++historyGeneration;
    if (route !== 'library') {
      const currentURL = `${window.location.pathname}${window.location.search}`;
      if (currentURL !== pathname) window.history.pushState(null, '', pathname);
      return;
    }
    const state = currentHistoryState();
    const key = stateKey(state);
    if (restoredStateKey === key) { restoredStateKey = ''; return; }
    if (!opaqueURLState) {
      const nextURL = `${pathname}${searchForLibraryURLState(state)}`;
      const currentURL = `${window.location.pathname}${window.location.search}`;
      if (currentURL !== nextURL) window.history.pushState(null, '', nextURL);
      return;
    }
    if (key === stateKey(defaultLibraryURLState)) {
      if (`${window.location.pathname}${window.location.search}` !== pathname) window.history.pushState(null, '', pathname);
      return;
    }
    const replaceLegacy = !new URLSearchParams(window.location.search).has('state') && window.location.search !== '';
    new ApiClient(get(authState).csrfToken).createURLState(state).then((token) => {
      if (generation !== historyGeneration) return;
      const nextURL = `${pathname}?state=${encodeURIComponent(token)}`;
      if (`${window.location.pathname}${window.location.search}` === nextURL) return;
      if (replaceLegacy) window.history.replaceState(null, '', nextURL);
      else window.history.pushState(null, '', nextURL);
    }).catch((error) => console.warn('Unable to protect library URL state', error));
  });

  $effect(() => {
    if (!browser) return;
    const restoreRoute = async () => {
      const generation = ++restoreGeneration;
      const nextRoute = appRouteFromPath(window.location.pathname);
      route = nextRoute;
      if (nextRoute !== 'library') {
        applyRestoredLibraryState(defaultLibraryURLState);
        return;
      }
      const token = opaqueURLState ? (new URLSearchParams(window.location.search).get('state')?.trim() ?? '') : '';
      try {
        const nextLibraryState = token ? await resolveOpaqueState(token) : libraryURLStateFromSearch(window.location.search);
        if (generation !== restoreGeneration) return;
        applyRestoredLibraryState(nextLibraryState);
      } catch (error) {
        if (generation !== restoreGeneration) return;
        console.warn('Unable to restore protected library history state', error);
        applyRestoredLibraryState(defaultLibraryURLState);
        window.history.replaceState(null, '', pathForAppRoute('library'));
      }
    };
    window.addEventListener('popstate', restoreRoute);
    return () => window.removeEventListener('popstate', restoreRoute);
  });

  // AuthenticatedApp only instantiates this workflow after session resolution,
  // so a direct preview URL can safely hydrate the file from the canonical API.
  // Normal grid opens already carry the complete File object and skip this fetch.
  $effect(() => {
    if (!browser || route !== 'library') return;
    const id = pendingPreviewID;
    if (!id || activeFile?.id === id) return;
    const controller = new AbortController();
    new ApiClient()
      .getFile(id, controller.signal)
      .then((file) => {
        if (!controller.signal.aborted && pendingPreviewID === id) activeFile = file;
      })
      .catch((error) => {
        if (controller.signal.aborted) return;
        if (pendingPreviewID === id) {
          activeFile = null;
          pendingPreviewID = '';
        }
        console.warn('Unable to restore media preview from URL', error);
      });
    return () => controller.abort();
  });

  function resetPage() {
    page = 1;
    transportPage = 1;
  }

  function reset() {
    selection = emptySelection();
    selectionAnchorID = '';
    activeFile = null;
    invalidateNavigation();
    clearViewerPreloadCache();
  }

  function submitSearch() {
    setSubmittedSearch(get(searchDraft).trim());
    resetPage();
    selection = emptySelection();
    selectionAnchorID = '';
    route = 'library';
  }

  function setSearch(value: string) {
    searchDraft.set(value);
    suggestionSearch.set(value.trim());
    if (searchDebounce) clearTimeout(searchDebounce);
    searchDebounce = setTimeout(submitSearch, 280);
  }

  function setSearchDraft(value: string) {
    suggestionSearch.set(value.trim());
  }

  function commitSearch(value: string) {
    if (searchDebounce) clearTimeout(searchDebounce);
    const query = value.trim();
    activeKind = '';
    searchDraft.set(query);
    suggestionSearch.set(query);
    setSubmittedSearch(query);
    resetPage();
    selection = emptySelection();
    selectionAnchorID = '';
    route = 'library';
  }

  function filterQuery() {
    return submittedQuery.trim();
  }

  function setKind(kind: string) {
    activeKind = '';
    commitSearch(kind ? replaceSidebarKind(get(searchDraft), `type:${kind}`) : get(searchDraft));
  }

  function runTagSearch(query: string) {
    activeKind = '';
    searchDraft.set(query);
    suggestionSearch.set(query);
    setSubmittedSearch(query);
    resetPage();
    selection = emptySelection();
    selectionAnchorID = '';
    activeFile = null;
    pendingPreviewID = '';
    route = 'library';
  }

  function runSavedSearch(saved: { query: string; sort: FileSort; order: SortOrder }) {
    const { query } = saved;
    sort = saved.sort;
    order = saved.order;
    activeKind = '';
    searchDraft.set(query);
    suggestionSearch.set(query);
    setSubmittedSearch(query);
    resetPage();
    selection = emptySelection();
    selectionAnchorID = '';
    route = 'library';
  }

  function applySuggestion(value: string) {
    const next = appendQueryTerm(get(searchDraft), value);
    searchDraft.set(next);
    suggestionSearch.set(next);
    setSubmittedSearch(next);
    resetPage();
    selection = emptySelection();
    selectionAnchorID = '';
    route = 'library';
  }

  function toggleSelect(file: FileItem, files: FileItem[] = [], range = false) {
    const targetSelected = selectionHas(selection, file.id);
    const anchorIndex = selectionAnchorID ? files.findIndex((candidate) => candidate.id === selectionAnchorID) : -1;
    const targetIndex = files.findIndex((candidate) => candidate.id === file.id);
    if (range && anchorIndex >= 0 && targetIndex >= 0) {
      const start = Math.min(anchorIndex, targetIndex);
      const end = Math.max(anchorIndex, targetIndex);
      selection = setSelectionRange(selection, files.slice(start, end + 1).map((candidate) => candidate.id), !targetSelected);
      if (!targetSelected) selectionAnchorID = file.id;
      else if (!selectionHas(selection, selectionAnchorID)) selectionAnchorID = '';
      return;
    }

    selection = toggleSelection(selection, file.id);
    if (!targetSelected) selectionAnchorID = file.id;
    else if (selectionAnchorID === file.id) selectionAnchorID = '';
  }

  function extendSelection(current: FileItem, target: FileItem, files: FileItem[]) {
    const currentIndex = files.findIndex((candidate) => candidate.id === current.id);
    const targetIndex = files.findIndex((candidate) => candidate.id === target.id);
    if (currentIndex < 0 || targetIndex < 0) return;

    let anchorIndex = selectionAnchorID ? files.findIndex((candidate) => candidate.id === selectionAnchorID) : -1;
    if (anchorIndex < 0) {
      selectionAnchorID = current.id;
      anchorIndex = currentIndex;
    }

    const rangeIDs = (from: number, to: number) => {
      const start = Math.min(from, to);
      const end = Math.max(from, to);
      return files.slice(start, end + 1).map((candidate) => candidate.id);
    };
    selection = setSelectionRange(selection, rangeIDs(anchorIndex, currentIndex), false);
    selection = setSelectionRange(selection, rangeIDs(anchorIndex, targetIndex), true);
  }

  function selectAll(optimisticCount: number, files: FileItem[] = []) {
    const requestID = ++selectionGeneration;
    selection = selectAllMatching(filterQuery(), optimisticCount, files.map((file) => file.id), requestID);
    selectionAnchorID = '';
    return requestID;
  }

  function applySnapshot(requestID: number, snapshotID: string, count: number) {
    selection = applySelectionSnapshot(selection, requestID, snapshotID, count);
  }

  function failSnapshot(requestID: number, error: string) {
    selection = failSelectionSnapshot(selection, requestID, error);
  }

  function applySnapshotMembership(snapshotID: string, candidates: string[], members: string[]) {
    selection = applySelectionMembership(selection, snapshotID, candidates, members);
  }

  function unknownSnapshotIDs(fileIDs: string[]) {
    return selectionUnknownIDs(selection, fileIDs);
  }

  function clearSelection() {
    selection = emptySelection();
    selectionAnchorID = '';
  }

  function isSelected(fileID: string) {
    return selectionHas(selection, fileID);
  }

  function selectedCount() {
    return selectionCount(selection);
  }

  function openPreview(file: FileItem, files: FileItem[] = [], retainedStartIndex = 0, pageSize = 60) {
    const localIndex = files.findIndex((candidate) => candidate.id === file.id);
    if (localIndex >= 0) page = Math.floor((Math.max(0, retainedStartIndex) + localIndex) / Math.max(1, pageSize)) + 1;
    clearViewerPreloadCache();
    invalidateNavigation();
    moveDirection = 1;
    activeFile = file;
    pendingPreviewID = file.id;
    route = 'library';
  }

  function updatePreview(file: FileItem) {
    if (activeFile?.id === file.id) activeFile = file;
  }

  function closePreview() {
    invalidateNavigation();
    activeFile = null;
    pendingPreviewID = '';
  }

  async function recoverMissingAnchor(direction: number, context: string, generation: number): Promise<void> {
    // A tag edit (or a changed query on a direct viewer URL) can remove the
    // displayed file from the listing. A deleted/nonmatching ID cannot be used
    // as a database cursor: choose a still-matching predecessor if available,
    // otherwise enter the first server-side matching file.
    const api = new ApiClient();
    const candidate = recoveryCandidate;
    let replacement: FileItem | undefined;
    let window: ViewerWindow<FileItem> | undefined;
    if (candidate) {
      try {
        const response = await api.filesAround(candidate.id, submittedQuery.trim(), sort, order, navigationCount);
        window = { anchor: candidate.id, context, complete: response.before.length < navigationCount && response.after.length < navigationCount, ...response };
        replacement = direction < 0 ? candidate : (response.after[0] ?? candidate);
        if (replacement.id !== candidate.id) {
          const nextResponse = await api.filesAround(replacement.id, submittedQuery.trim(), sort, order, navigationCount);
          window = { anchor: replacement.id, context, complete: nextResponse.before.length < navigationCount && nextResponse.after.length < navigationCount, ...nextResponse };
        }
      } catch {
        // The old predecessor or its successor may have been removed in the
        // same bulk mutation. Never apply a window anchored to another file.
        replacement = undefined;
        window = undefined;
      }
    }
    if (!replacement) {
      const page = await api.listFiles({ query: submittedQuery.trim(), sort, order, limit: 1 });
      replacement = page.files[0];
      if (replacement) {
        const response = await api.filesAround(replacement.id, submittedQuery.trim(), sort, order, navigationCount);
        window = { anchor: replacement.id, context, complete: response.before.length < navigationCount && response.after.length < navigationCount, ...response };
      }
    }
    if (generation !== navigationGeneration || context !== navigationContext()) return;
    if (!replacement || !window) { closePreview(); return; }
    recoveryCandidate = null;
    clearViewerPreloadCache();
    navigationWindow = window;
    activeFile = replacement;
    pendingPreviewID = replacement.id;
    navigationError = '';
    replenishNavigationWindow();
  }

  function movePreview(delta: number) {
    // Serialize keypresses so a rapid sequence applies each step to the preceding
    // result. Closing the viewer or a mutation invalidates queued steps.
    const generation = navigationGeneration;
    navigationQueue = navigationQueue.catch(() => undefined).then(async () => {
      const file = activeFile;
      if (!file || generation !== navigationGeneration) return;
      try {
        const context = navigationContext();
        let window = navigationWindow;
        if (!window || window.anchor !== file.id || window.context !== context || !windowNeighbor(window, delta)) {
          window = await fetchNavigationWindow(file);
        }
        if (generation !== navigationGeneration || activeFile?.id !== file.id || navigationContext() !== context) return;
        const next = windowNeighbor(window, delta);
        if (!next) return; // singleton listing
        // PreviewDialog owns speculative preload lifetime: the next file's preload
        // is usually already in flight and must survive this step.
        navigationWindow = advanceViewerWindow(window, file, delta);
        moveDirection = delta < 0 ? -1 : 1;
        activeFile = next;
        pendingPreviewID = next.id;
        navigationError = '';
        replenishNavigationWindow();
      } catch (error) {
        if (generation !== navigationGeneration) return;
        if (error instanceof ApiError && error.status === 404) {
          try { await recoverMissingAnchor(delta, navigationContext(), generation); }
          catch (recoveryError) { navigationError = String(recoveryError); }
        } else reportNavigationError(error, generation);
      }
    });
    return navigationQueue;
  }

  async function removalReplacement(): Promise<FileItem | null> {
    const file = activeFile;
    if (!file) return null;
    try {
      const window = await fetchNavigationWindow(file);
      if (!window.before.length && !window.after.length) return null;
      // Wraparound is correct for Previous, but deleting the first file must
      // advance to the next remaining file, as the old deletion workflow did.
      // This one-record listing read is only needed when deleting the active file.
      const first = await new ApiClient().listFiles({ query: submittedQuery.trim(), sort, order, limit: 1 });
      if (first.files[0]?.id === file.id) return window.after[0] ?? null;
      return window.before[0] ?? window.after[0] ?? null;
    } catch { return null; }
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.defaultPrevented || isEditableShortcutTarget(event.target)) return;

    if (matchesShortcut(event, 'Escape')) {
      if (activeFile) closePreview();
      else if (selectionActive(selection)) clearSelection();
      return;
    }
    if (activeFile && (matchesShortcut(event, 'ArrowLeft') || matchesShortcut(event, 'k'))) {
      event.preventDefault();
      movePreview(-1);
      return;
    }
    if (activeFile && (matchesShortcut(event, 'ArrowRight') || matchesShortcut(event, 'j'))) {
      event.preventDefault();
      movePreview(1);
    }
  }

  function setRoute(next: string) {
    route = appRouteFromPath(pathForAppRoute(next));
    if (route !== 'library') {
      activeFile = null;
      pendingPreviewID = '';
      selection = emptySelection();
      selectionAnchorID = '';
    }
  }

  return {
    searchDraft,
    submittedSearch,
    suggestionSearch,
    get route() { return route; },
    set route(value: AppRoute) { route = value; },
    get activeKind() { return activeKind; },
    get sort() { return sort; },
    set sort(value: FileSort) { sort = value; resetPage(); },
    get order() { return order; },
    set order(value: SortOrder) { order = value; resetPage(); },
    get page() { return page; },
    set page(value: number) { page = normalizePage(value); },
    get transportPage() { return transportPage; },
    get selection() { return selection; },
    get selectionPending() { return selectionPending(selection); },
    get selectionError() { return selectionError(selection); },
    get selectionSnapshotID() { return selectionSnapshotID(selection); },
    get selectionRequestID() { return selectionRequestID(selection); },
    get activeFile() { return activeFile; },
    get pendingPreviewID() { return pendingPreviewID; },
    get preloadPrev() { return navigationWindow && navigationWindow.anchor === activeFile?.id ? navigationWindow.before[0] : undefined; },
    /** The files that follow in the direction of travel, nearest first. */
    get preloadAhead() {
      if (!navigationWindow || navigationWindow.anchor !== activeFile?.id) return [];
      return moveDirection < 0 ? navigationWindow.before : navigationWindow.after;
    },
    get moveDirection() { return moveDirection; },
    get preloadNext() { return navigationWindow && navigationWindow.anchor === activeFile?.id ? navigationWindow.after[0] : undefined; },
    get navigationError() { return navigationError; },
    invalidateNavigation,
    removalReplacement,

    setPaginationEnabled(value: boolean) {
      paginationEnabled = value;
      transportPage = value ? page : (pendingPreviewID ? transportPage : 1);
    },
    reset,
    submitSearch,
    setSearch,
    setSearchDraft,
    commitSearch,
    filterQuery,
    setKind,
    runTagSearch,
    runSavedSearch,
    applySuggestion,
    toggleSelect,
    extendSelection,
    selectAll,
    applySnapshot,
    failSnapshot,
    applySnapshotMembership,
    unknownSnapshotIDs,
    clearSelection,
    isSelected,
    selectedCount,
    openPreview,
    updatePreview,
    closePreview,
    movePreview,
    handleKeydown,
    setRoute
  };
}

function get<T>(store: { subscribe: (run: (value: T) => void) => () => void }): T {
  let value: T;
  const unsubscribe = store.subscribe((next) => (value = next));
  unsubscribe();
  return value!;
}
