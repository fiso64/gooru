<script lang="ts">
  import { tick, untrack } from 'svelte';
  import AppShell from '$lib/components/AppShell.svelte';
  import ActionDialog from '$lib/components/ActionDialog.svelte';
  import SavedSearchDialog, { type SavedSearchFields } from '$lib/components/SavedSearchDialog.svelte';
  import { fileSortOptions, sortOrderLabel } from '$lib/utils/fileSort';
  import FileTagDialog from '$lib/components/FileTagDialog.svelte';
  import GlobalFileDrop from '$lib/components/GlobalFileDrop.svelte';
  import Icon from '$lib/components/Icon.svelte';
  import GridViewMenu from '$lib/components/GridViewMenu.svelte';
  import JobsView from '$lib/components/JobsView.svelte';
  import MediaGrid from '$lib/components/MediaGrid.svelte';
  import PreviewDialog from '$lib/components/PreviewDialog.svelte';
  import SettingsView from '$lib/components/SettingsView.svelte';
  import ShortcutsView from '$lib/components/ShortcutsView.svelte';
  import TagsView from '$lib/components/TagsView.svelte';
  import UploadPanel from '$lib/components/UploadPanel.svelte';
  import { ApiClient, ApiError } from '$lib/api/client';
  import { createFileDownload, type FileDownloadSelector } from '$lib/api/fileDownloads';
  import { createFileSelection, deleteFileSelection, fileSelectionMembers } from '$lib/api/fileSelections';
  import { canFindSimilarToSearch, similarTo, similarToFiles, similarToSearch, smartOrder } from '$lib/search/tokens';
  import { authState } from '$lib/stores/auth';
  import { hasRuntimeCapability, runtimeCapability, runtimeConfig } from '$lib/stores/runtimeConfig';
  import { createFileCountQuery, createFileFacetsQuery, createFilesQuery, createFileRemovalMutation, createFilesRemovalMutation, createTagMutation, pageTokenOffset, type FileSort } from '$lib/queries/files';
  import { createCancelJobMutation, createJobQuery, createJobsQuery } from '$lib/queries/jobs';
  import {
    createSavedSearchCreateMutation,
    createSavedSearchDeleteMutation,
    createSavedSearchesQuery,
    createSavedSearchUpdateMutation,
    createSuggestionsQuery,
    createTagsQuery,
    createUploadMutation,
    createUploadTargetsQuery,
    refreshUploadQueries
  } from '$lib/queries/library';
  import { createLibraryWorkflow } from '$lib/state/libraryWorkflow.svelte';
  import { selectionRequest } from '$lib/state/selection';
  import { createTagWorkflow } from '$lib/state/tagWorkflow.svelte';
  import { createUploadWorkflow } from '$lib/state/uploadWorkflow.svelte';
  import { createLibraryCheck, lookUpHashes } from '$lib/state/libraryCheck';
  import { createURLDownloads } from '$lib/state/urlDownloads.svelte';
  import { heldURLImportID, type UploadItem } from '$lib/state/uploadItems';
  import { downloadURL, releaseURLImports, type URLImport } from '$lib/api/urlImports';
  import { createUploadTagReconciliationWave, groupPendingTagSyncs, type UploadTagSyncGroup } from '$lib/state/uploadTagReconciliation';
  import { errorMessage } from '$lib/utils/format';
  import { matchesShortcut, matchesShortcutCode, isEditableShortcutTarget, libraryShortcutAction } from '$lib/utils/keyboard';
  import { queryWithoutSidebarKind } from '$lib/utils/sidebarKinds';
  import { useQueryClient } from '@tanstack/svelte-query';
  import type { FileItem, Job, SavedSearch } from '$lib/api/types';

  const uploadMetadataRefreshIntervalMs = 2000;
  const pagedMode = $derived($runtimeConfig.paginationMode === 'paged');

  const queryClient = useQueryClient();
  const library = createLibraryWorkflow(undefined, untrack(() => pagedMode));
  const searchDraft = library.searchDraft;
  const submittedSearch = library.submittedSearch;
  const suggestionSearch = library.suggestionSearch;
  const tagWorkflow = createTagWorkflow();
  const upload = createUploadWorkflow({
    // Files that are uploaded at once are compared by the upload itself.
    onStagedChange: (staged) => libraryCheck.sync(upload.autoUpload ? [] : staged)
  });
  let checkingFiles = $state(0);
  const matchUploads = (body: { sizes?: number[]; hashes?: string[] }) => new ApiClient($authState.csrfToken).matchUploads(body);
  const lookUpStaged = (hashes: string[]) => lookUpHashes(matchUploads, hashes);
  const libraryCheck = createLibraryCheck({
    match: matchUploads,
    onResults: (results) => upload.applyLibraryCheck(results),
    onRemaining: (count) => (checkingFiles = count)
  });
  const urlDownloads = createURLDownloads({
    download: (url, onProgress, signal) => downloadURL($authState.csrfToken, url, onProgress, signal),
    release: (ids) => releaseURLImports($authState.csrfToken, ids),
    onDownloaded: stageURLImports
  });
  // Downloads the server keeps for rows in the upload list.
  const heldURLImports = new Set<string>();

  let authScope = $state(0);
  let observedCSRF = $state($authState.csrfToken);
  let loadMoreSentinel = $state<HTMLDivElement | undefined>();
  let cancelRequestedJobID = $state('');
  let jobsDrawerOpen = $state(false);
  let bulkDownloadBusy = $state(false);
  let bulkDownloadError = $state('');
  let bulkDownloadURL = $state('');
  let nestedPreviewNavigation = $state(false);
  let observedItemsPerPage = $state($runtimeConfig.itemsPerPage);
  let observedPagedMode = $state(untrack(() => pagedMode));
  let trackUploadResults = $state(false);
  let uploadResultsFloor = $state(0);
  let observedUploadResultQueryKey = $state('');
  let observedSelectionSnapshotID = $state('');
  let uploadMetadataRefreshTimer: number | undefined;
  let uploadMetadataRefreshPromise: Promise<number | undefined> | null = null;
  let selectionSnapshotPromise: Promise<void> | null = null;
  const selectionMembershipPending = new Set<string>();
  const selectionMembershipRuns = new Set<Promise<void>>();
  const uploadTagReconciliation = createUploadTagReconciliationWave(() => refreshUploadQueries(queryClient).catch(() => undefined));
  let fileMetadata = $state<{
    total_count: number;
    library_count: number;
    facets?: { kind?: Array<{ value: string; count: number }> };
  } | null>(null);
  let actionDialog = $state<{
    kind: 'none' | 'save-delete' | 'bulk-selected' | 'bulk-remove-selected' | 'bulk-untrack-selected' | 'bulk-delete-selected' | 'bulk-delete-or-untrack-selected' | 'untrack-file' | 'delete-file';
    value: string;
    error: string;
    busy: boolean;
    id: string;
    name: string;
  }>({ kind: 'none', value: '', error: '', busy: false, id: '', name: '' });
  let savedSearchDialog = $state<{ saved?: SavedSearch } | null>(null);
  let fileTagDialog = $state<{ file: FileItem | null; mode: 'add' | 'remove'; fromSelection: boolean; initialTags: string }>({ file: null, mode: 'add', fromSelection: false, initialTags: '' });

  const filesQuery = createFilesQuery(
    () => Boolean($authState.user),
    () => $submittedSearch,
    () => '',
    () => library.sort,
    () => library.order,
    () => authScope,
    () => library.route === 'library',
    () => $runtimeConfig.itemsPerPage,
    () => pagedMode,
    () => (pagedMode ? library.page : library.transportPage) - 1
  );
  const sidebarBaseQuery = $derived(queryWithoutSidebarKind($submittedSearch));
  const kindFacetsQuery = createFileFacetsQuery(() => Boolean($authState.user), () => sidebarBaseQuery, () => authScope, () => library.route === 'library' && sidebarBaseQuery !== $submittedSearch);
  const uploadResultsCountQuery = createFileCountQuery(() => Boolean($authState.user), () => $submittedSearch, () => authScope, () => library.route === 'library' && trackUploadResults);
  const uploadJobQuery = createJobQuery(() => $authState.csrfToken, () => upload.activeJobID, () => authScope);
  const jobsQuery = createJobsQuery(() => Boolean($authState.user), () => authScope, () => 50);
  const savedSearchesQuery = createSavedSearchesQuery(() => Boolean($authState.user), () => authScope);
  const tagsQuery = createTagsQuery(() => Boolean($authState.user), () => authScope);
  const uploadTargetsQuery = createUploadTargetsQuery(() => Boolean($authState.user), () => authScope);
  const suggestionsQuery = createSuggestionsQuery(() => Boolean($authState.user), () => $suggestionSearch, () => $submittedSearch, () => authScope);

  const tagMutation = createTagMutation(() => $authState.csrfToken, queryClient);
  const fileRemovalMutation = createFileRemovalMutation(() => $authState.csrfToken, queryClient);
  const filesRemovalMutation = createFilesRemovalMutation(() => $authState.csrfToken, queryClient);
  const uploadMutation = createUploadMutation(() => $authState.csrfToken);
  const cancelJobMutation = createCancelJobMutation(() => $authState.csrfToken, queryClient);
  const createSavedSearchMutation = createSavedSearchCreateMutation(() => $authState.csrfToken, queryClient);
  const updateSavedSearchMutation = createSavedSearchUpdateMutation(() => $authState.csrfToken, queryClient);
  const deleteSavedSearchMutation = createSavedSearchDeleteMutation(() => $authState.csrfToken, queryClient);

  const loadedFiles = $derived(filesQuery.data?.pages.flatMap((page) => page.files) ?? []);
  const retainedStartIndex = $derived(pagedMode ? 0 : pageTokenOffset(String(filesQuery.data?.pageParams[0] ?? '')));
  const activeJobs = $derived((jobsQuery.data?.items ?? []).filter((job) => job.status === 'pending' || job.status === 'running'));
  const ranked = $derived(smartOrder($submittedSearch));
  const smartSearchOn = $derived(hasRuntimeCapability($runtimeConfig, runtimeCapability.smartSearch));
  // Selecting everything only keeps the search, so that is what is compared with.
  const similarToSelection = $derived.by(() => {
    const { selection } = library;
    if (!smartSearchOn) return '';
    if (selection.mode === 'snapshot') return canFindSimilarToSearch(selection.query) ? similarToSearch(selection.query) : '';
    return selection.ids.size ? similarToFiles([...selection.ids]) : '';
  });
  const fileMetadataKey = $derived(`${authScope}|${$submittedSearch}|${library.sort}|${library.order}|${$runtimeConfig.paginationMode}`);
  const uploadResultQueryKey = $derived(`${authScope}|${$submittedSearch}`);
  // Keep the grid snapshot separate from server-refreshed counts. Upload-time metadata can
  // update visible counts without changing the rows/virtual geometry until Refresh results.
  const gridSnapshotTotalCount = $derived(fileMetadata?.total_count ?? loadedFiles.length);
  const liveCurrentQueryCount = $derived(trackUploadResults
    ? (uploadResultsCountQuery.data?.total_count ?? gridSnapshotTotalCount)
    : gridSnapshotTotalCount);
  const liveLibraryCount = $derived(tagsQuery.data?.library_count ?? fileMetadata?.library_count ?? loadedFiles.length);
  const uploadResultsBaseline = $derived(Math.max(uploadResultsFloor, gridSnapshotTotalCount));
  const newUploadResultCount = $derived(trackUploadResults ? Math.max(0, liveCurrentQueryCount - uploadResultsBaseline) : 0);
  const pagedPageCount = $derived(Math.max(1, Math.ceil(gridSnapshotTotalCount / $runtimeConfig.itemsPerPage)));
  const selectedCount = $derived(library.selectedCount());
  const sidebarKindCounts = $derived(
    sidebarBaseQuery !== $submittedSearch
      ? (kindFacetsQuery.data?.facets?.kind ?? [])
      : (fileMetadata?.facets?.kind ?? tagsQuery.data?.facets?.kind ?? [])
  );

  $effect(() => {
    const targets = uploadTargetsQuery.data?.items ?? [];
    if (!targets.length || upload.targetID) return;
    const target = targets[0];
    upload.setTarget(target.id, target.added_at_strategy ?? 'queue', target.default_tags ?? []);
  });

  $effect(() => {
    const csrf = $authState.csrfToken;
    if (csrf === observedCSRF) return;
    observedCSRF = csrf;
    authScope += 1;
    queryClient.clear();
    library.reset();
    tagWorkflow.reset();
    upload.reset();
    urlDownloads.clear();
    fileMetadata = null;
    trackUploadResults = false;
    uploadResultsFloor = 0;
    cancelRequestedJobID = '';
    jobsDrawerOpen = false;
    bulkDownloadBusy = false;
    bulkDownloadError = '';
    bulkDownloadURL = '';
    stopUploadMetadataRefresh();
    closeActionDialog();
    closeSavedSearchDialog();
    closeFileTagDialog();
  });

  $effect(() => {
    fileMetadataKey;
    fileMetadata = null;
  });

  $effect(() => {
    const key = uploadResultQueryKey;
    if (key === observedUploadResultQueryKey) return;
    observedUploadResultQueryKey = key;
    trackUploadResults = upload.busy;
    uploadResultsFloor = gridSnapshotTotalCount;
  });

  $effect(() => {
    library.setPaginationEnabled(pagedMode);
    const itemsPerPage = $runtimeConfig.itemsPerPage;
    if (itemsPerPage === observedItemsPerPage && pagedMode === observedPagedMode) return;
    observedItemsPerPage = itemsPerPage;
    observedPagedMode = pagedMode;
    library.page = 1;
  });

  $effect(() => {
    fileMetadataKey;
    const metadataPage = filesQuery.data?.pages.find((page) => page.facets);
    if (!metadataPage) return;
    fileMetadata = {
      total_count: metadataPage.total_count,
      library_count: metadataPage.library_count,
      facets: metadataPage.facets
    };
  });

  $effect(() => {
    const job = uploadJobQuery.data;
    if (!job) return;
    const result = upload.applyJob(job);
    if (result.completed) reconcilePendingUploadItemTags();
    if (result.changedFiles && !trackUploadResults) {
      trackUploadResults = true;
      uploadResultsFloor = gridSnapshotTotalCount;
    }
    if (result.completed && !upload.busy && !upload.activeJobIDs.length) {
      void finishUploadMetadataRefresh();
    }
  });

  $effect(() => {
    if (uploadJobQuery.isError) upload.applyJobError(uploadJobQuery.error);
  });

  $effect(() => {
    if (!library.activeFile) nestedPreviewNavigation = false;
  });

  $effect(() => {
    if (selectedCount === 0) bulkDownloadError = '';
  });

  $effect(() => {
    const nextSnapshotID = library.selectionSnapshotID;
    const csrf = $authState.csrfToken;
    if (nextSnapshotID === observedSelectionSnapshotID) return;
    const previousSnapshotID = observedSelectionSnapshotID;
    observedSelectionSnapshotID = nextSnapshotID;
    if (previousSnapshotID) void deleteFileSelection(csrf, previousSnapshotID).catch(() => undefined);
  });

  $effect(() => {
    library.selection;
    loadedFiles;
    syncSelectionMembership();
  });

  $effect(() => {
    const files = loadedFiles;
    if (!files.length) return;
    untrack(() => {
      const tagsByID = new Map(files.map((file) => [file.id, file.tags ?? []]));
      upload.items.forEach((item, index) => {
        if (!item.remoteFileID || !tagsByID.has(item.remoteFileID)) return;
        const expectedBaseTags = item.tagSyncBaseTags ? [...item.tagSyncBaseTags] : undefined;
        rebaseUploadItemTagsFromRemote(index, tagsByID.get(item.remoteFileID) ?? [], expectedBaseTags);
      });
    });
  });

  function libraryCursorFile(target: EventTarget | null) {
    if (!(target instanceof Element)) return null;
    const fileID = target.closest<HTMLElement>('.thumb-open[data-file-id]')?.dataset.fileId;
    return fileID ? (loadedFiles.find((file) => file.id === fileID) ?? null) : null;
  }

  function singleSelectedFileID() {
    if (selectedCount !== 1) return '';
    const loaded = loadedFiles.find((file) => library.isSelected(file.id));
    if (loaded) return loaded.id;
    const selection = library.selection;
    if (selection.mode === 'explicit') return [...selection.ids][0] ?? '';
    const candidates = new Set([...selection.optimisticIDs, ...selection.knownMembers, ...selection.includedIDs]);
    for (const excluded of selection.excludedIDs) candidates.delete(excluded);
    return candidates.size === 1 ? ([...candidates][0] ?? '') : '';
  }

  function openFileTagDialog(file: FileItem, mode: 'add' | 'remove', fromSelection: boolean) {
    fileTagDialog = { file, mode, fromSelection, initialTags: file.tags.join(' ') };
  }

  function closeFileTagDialog() {
    const { file, fromSelection, initialTags } = fileTagDialog;
    fileTagDialog = { file: null, mode: 'add', fromSelection: false, initialTags: '' };
    if (!file) return;
    const fileID = file.id;
    // Drafts are shared with the viewer; an abandoned one must not turn up there.
    tagWorkflow.updateDraft(fileID, '');
    if (fromSelection && file.tags.join(' ') !== initialTags) library.clearSelection();
    void tick().then(() => {
      const target = Array.from(document.querySelectorAll<HTMLElement>('.thumb-open[data-file-id]'))
        .find((element) => element.dataset.fileId === fileID);
      target?.focus();
    });
  }

  async function openTagShortcut(mode: 'add' | 'remove', cursorFile: FileItem | null) {
    if (selectedCount === 0) {
      if (cursorFile) openFileTagDialog(cursorFile, mode, false);
      return;
    }
    if (selectedCount > 1) {
      if (mode === 'add') bulkTagSelected();
      else bulkUntagSelected();
      return;
    }

    const loaded = loadedFiles.find((file) => library.isSelected(file.id));
    if (loaded) {
      openFileTagDialog(loaded, mode, true);
      return;
    }

    const fileID = singleSelectedFileID();
    if (fileID) {
      try {
        openFileTagDialog(await new ApiClient().getFile(fileID), mode, true);
        return;
      } catch {
        // Fall through to the existing selection modal when the sole row is not materializable.
      }
    }
    if (mode === 'add') bulkTagSelected();
    else bulkUntagSelected();
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.defaultPrevented) return;
    const editable = isEditableShortcutTarget(event.target);
    const cursorFile = selectedCount === 0 ? libraryCursorFile(event.target) : null;
    const shortcutsKey = matchesShortcut(event, '?') || matchesShortcut(event, '?', { shift: true }) || matchesShortcutCode(event, 'Slash', { shift: true });
    if (shortcutsKey && !editable) {
      event.preventDefault();
      setRoute('shortcuts');
      return;
    }

    if (!editable && library.route === 'library' && !library.activeFile && actionDialog.kind === 'none' && !savedSearchDialog && !fileTagDialog.file) {
      const action = libraryShortcutAction(event.key, {
        selectedCount,
        cursorAvailable: Boolean(cursorFile),
        shiftKey: event.shiftKey,
        altKey: event.altKey,
        ctrlKey: event.ctrlKey,
        metaKey: event.metaKey
      });
      if (action) {
        event.preventDefault();
        if (action === 'select-all') selectAllFiles();
        else if (action === 'download-selected') void bulkDownloadSelected();
        else if (action === 'tag-selected') void openTagShortcut('add', cursorFile);
        else if (action === 'untag-selected') void openTagShortcut('remove', cursorFile);
        else if (action === 'untrack-selected') {
          if (selectedCount > 0) bulkUntrackSelected();
          else if (cursorFile) untrackPreview(cursorFile);
        } else {
          if (selectedCount > 0) bulkDeleteSelected();
          else if (cursorFile) deletePreview(cursorFile);
        }
        return;
      }
    }

    if (nestedPreviewNavigation && library.activeFile && (event.key === 'ArrowLeft' || event.key === 'ArrowRight' || event.key === 'j' || event.key === 'k')) return;
    library.handleKeydown(event);
  }

  function selectAllFiles() {
    const requestID = library.selectAll(gridSnapshotTotalCount, loadedFiles);
    const query = library.filterQuery();
    const csrf = $authState.csrfToken;
    const run = createFileSelection(csrf, query)
      .then(async (snapshot) => {
        library.applySnapshot(requestID, snapshot.id, snapshot.count);
        if (library.selectionSnapshotID !== snapshot.id) {
          await deleteFileSelection(csrf, snapshot.id).catch(() => undefined);
          return;
        }
        syncSelectionMembership();
      })
      .catch((error) => library.failSnapshot(requestID, errorMessage(error)));
    selectionSnapshotPromise = run;
    void run.finally(() => {
      if (selectionSnapshotPromise === run) selectionSnapshotPromise = null;
    });
  }

  function syncSelectionMembership() {
    const snapshotID = library.selectionSnapshotID;
    if (!snapshotID) return;
    const candidates = library.unknownSnapshotIDs(loadedFiles.map((file) => file.id)).filter((fileID) => {
      const key = `${snapshotID}:${fileID}`;
      if (selectionMembershipPending.has(key)) return false;
      selectionMembershipPending.add(key);
      return true;
    });
    if (!candidates.length) return;

    const csrf = $authState.csrfToken;
    const run = fileSelectionMembers(csrf, snapshotID, candidates)
      .then((members) => library.applySnapshotMembership(snapshotID, candidates, members))
      .catch((error) => {
        if (error instanceof ApiError && error.code === 'selection_expired' && library.selectionSnapshotID === snapshotID) {
          library.failSnapshot(library.selectionRequestID, errorMessage(error));
        }
      })
      .finally(() => {
        for (const fileID of candidates) selectionMembershipPending.delete(`${snapshotID}:${fileID}`);
        selectionMembershipRuns.delete(run);
      });
    selectionMembershipRuns.add(run);
  }

  async function ensureSelectionReady() {
    if (library.selectionPending && selectionSnapshotPromise) await selectionSnapshotPromise;
    if (library.selectionError) throw new Error(library.selectionError);
    if (library.selectionPending) throw new Error('Selection snapshot is still loading.');
    syncSelectionMembership();
    if (selectionMembershipRuns.size) await Promise.allSettled([...selectionMembershipRuns]);
    if (library.selectionError) throw new Error(library.selectionError);
    return selectionRequest(library.selection);
  }

  function setRoute(route: string) {
    jobsDrawerOpen = false;
    library.setRoute(route);
  }

  function toggleJobsDrawer() {
    jobsDrawerOpen = !jobsDrawerOpen;
  }

  function closeJobsDrawer() {
    jobsDrawerOpen = false;
  }

  function closeActionDialog() {
    actionDialog = { kind: 'none', value: '', error: '', busy: false, id: '', name: '' };
  }

  function closeSavedSearchDialog() {
    savedSearchDialog = null;
  }

  function createSavedSearch() {
    savedSearchDialog = {};
  }

  function editSavedSearch(id: string) {
    const saved = savedSearchesQuery.data?.items.find((item) => item.id === id);
    if (saved) savedSearchDialog = { saved };
  }

  async function saveSavedSearch(id: string | undefined, body: SavedSearchFields) {
    if (!id) {
      await createSavedSearchMutation.mutateAsync(body);
      return;
    }
    // Renaming one also changes the searches that refer to it, so the one shown
    // in the library need not be the edited one.
    const matching = library.route === 'library'
      ? (savedSearchesQuery.data?.items ?? []).filter((item) => item.query === library.filterQuery())
      : [];
    const shown = matching.find((item) => item.id === id) ?? matching[0];
    await updateSavedSearchMutation.mutateAsync({ id, body });
    const now = shown && savedSearchesQuery.data?.items.find((item) => item.id === shown.id);
    if (now && (now.query !== shown.query || now.sort !== shown.sort || now.order !== shown.order)) library.runSavedSearch(now);
  }

  function deleteSavedSearch(id: string, name: string) {
    actionDialog = { kind: 'save-delete', value: '', error: '', busy: false, id, name };
  }

  function untrackPreview(file: { id: string; name: string }) {
    actionDialog = { kind: 'untrack-file', value: '', error: '', busy: false, id: file.id, name: file.name };
  }

  function deletePreview(file: { id: string; name: string }) {
    actionDialog = { kind: 'delete-file', value: '', error: '', busy: false, id: file.id, name: file.name };
  }

  function bulkTagSelected() {
    actionDialog = { kind: 'bulk-selected', value: '', error: '', busy: false, id: '', name: '' };
  }

  function bulkUntagSelected() {
    actionDialog = { kind: 'bulk-remove-selected', value: '', error: '', busy: false, id: '', name: '' };
  }

  function bulkUntrackSelected() {
    actionDialog = { kind: 'bulk-untrack-selected', value: '', error: '', busy: false, id: '', name: '' };
  }

  function bulkDeleteSelected() {
    actionDialog = { kind: 'bulk-delete-selected', value: '', error: '', busy: false, id: '', name: '' };
  }

  async function requestFileDownload(selector: FileDownloadSelector) {
    const download = await createFileDownload($authState.csrfToken, selector);
    const url = new URL(download.url, window.location.origin);
    if (url.origin !== window.location.origin || !url.pathname.startsWith('/api/v1/file-downloads/')) {
      throw new Error('Server returned an invalid file download URL.');
    }
    bulkDownloadURL = url.href;
  }

  async function bulkDownloadSelected() {
    if (bulkDownloadBusy || selectedCount <= 0) return;
    bulkDownloadBusy = true;
    bulkDownloadError = '';
    try {
      await requestFileDownload(await ensureSelectionReady());
    } catch (error) {
      bulkDownloadError = errorMessage(error);
    } finally {
      bulkDownloadBusy = false;
    }
  }

  function isBulkTagDialog(kind = actionDialog.kind) {
    return kind === 'bulk-selected' || kind === 'bulk-remove-selected';
  }

  async function submitActionDialog() {
    if (actionDialog.busy || actionDialog.kind === 'none') return;
    const value = actionDialog.value.trim();
    if (isBulkTagDialog() && !value) {
      actionDialog = { ...actionDialog, error: 'Enter at least one tag.' };
      return;
    }
    actionDialog = { ...actionDialog, busy: true, error: '' };
    try {
      if (actionDialog.kind === 'save-delete') {
        await deleteSavedSearchMutation.mutateAsync(actionDialog.id);
      } else if (actionDialog.kind === 'bulk-selected') {
        const selector = await ensureSelectionReady();
        const changed = await tagWorkflow.bulkSelected(selector, value, 'add', (variables) => tagMutation.mutateAsync(variables));
        if (changed) library.clearSelection();
      } else if (actionDialog.kind === 'bulk-remove-selected') {
        const selector = await ensureSelectionReady();
        const changed = await tagWorkflow.bulkSelected(selector, value, 'remove', (variables) => tagMutation.mutateAsync(variables));
        if (changed) library.clearSelection();
      } else if (actionDialog.kind === 'bulk-untrack-selected' || actionDialog.kind === 'bulk-delete-selected' || actionDialog.kind === 'bulk-delete-or-untrack-selected') {
        const selector = await ensureSelectionReady();
        await filesRemovalMutation.mutateAsync({
          ...selector,
          mode: actionDialog.kind === 'bulk-delete-selected'
            ? 'delete'
            : actionDialog.kind === 'bulk-delete-or-untrack-selected'
              ? 'delete_or_untrack'
              : 'untrack'
        });
        library.clearSelection();
      } else if (actionDialog.kind === 'untrack-file' || actionDialog.kind === 'delete-file') {
        const removedID = actionDialog.id;
        const wasViewingRemovedFile = library.activeFile?.id === removedID;
        // Resolve the predecessor before deletion, while the file is still a
        // valid server-side anchor. Never infer it from the loaded grid page.
        const replacement = wasViewingRemovedFile ? await library.removalReplacement() : null;
        const removedLocalIndex = loadedFiles.findIndex((file) => file.id === removedID);
        await fileRemovalMutation.mutateAsync({ id: removedID, mode: actionDialog.kind === 'delete-file' ? 'delete' : 'untrack' });
        if (wasViewingRemovedFile && library.activeFile?.id === removedID) {
          if (replacement) {
            // Only the first record on a paged grid can select a predecessor
            // from the previous grid page; keep the existing page in other cases.
            if (pagedMode && removedLocalIndex === 0 && library.page > 1) library.page -= 1;
            library.openPreview(replacement);
          } else library.closePreview();
        } else {
          // A removal outside the active viewer still changes listing membership.
          library.invalidateNavigation(true);
        }
        for (let index = upload.items.length - 1; index >= 0; index -= 1) {
          if (upload.items[index]?.remoteFileID === actionDialog.id) upload.removeAt(index);
        }
      }
      closeActionDialog();
    } catch (error) {
      if (error instanceof ApiError && error.code === 'file_not_managed' && actionDialog.kind === 'bulk-delete-selected') {
        actionDialog = { ...actionDialog, kind: 'bulk-delete-or-untrack-selected', busy: false, error: '' };
        return;
      }
      actionDialog = { ...actionDialog, busy: false, error: errorMessage(error) };
    }
  }

  function beginTrackingUploadResults() {
    if (trackUploadResults) return;
    trackUploadResults = true;
    uploadResultsFloor = gridSnapshotTotalCount;
  }

  async function refreshUploadMetadata(forceAfterCurrent = false) {
    if (uploadMetadataRefreshPromise) {
      const currentResult = await uploadMetadataRefreshPromise;
      if (!forceAfterCurrent) return currentResult;
    }

    const run = (async () => {
      let currentViewTotal: number | undefined;
      const requests: Promise<unknown>[] = [
        tagsQuery.refetch(),
        jobsQuery.refetch()
      ];
      // Fetching ignores that a query is off; without data nothing shows it.
      if (kindFacetsQuery.data) requests.push(kindFacetsQuery.refetch());
      if (trackUploadResults) {
        requests.push(uploadResultsCountQuery.refetch().then((result) => {
          currentViewTotal = result.data?.total_count;
        }));
      }
      await Promise.allSettled(requests);
      return currentViewTotal;
    })();

    uploadMetadataRefreshPromise = run;
    try {
      return await run;
    } finally {
      if (uploadMetadataRefreshPromise === run) uploadMetadataRefreshPromise = null;
    }
  }

  async function finishUploadMetadataRefresh() {
    stopUploadMetadataRefresh();
    const finalTotal = await refreshUploadMetadata(true);
    if (!upload.busy && !upload.activeJobIDs.length && finalTotal != null && finalTotal <= uploadResultsBaseline) {
      trackUploadResults = false;
    }
    return finalTotal;
  }

  function startUploadMetadataRefresh() {
    beginTrackingUploadResults();
    if (uploadMetadataRefreshTimer) return;
    uploadMetadataRefreshTimer = window.setInterval(() => void refreshUploadMetadata(), uploadMetadataRefreshIntervalMs);
  }

  function stopUploadMetadataRefresh() {
    if (!uploadMetadataRefreshTimer) return;
    window.clearInterval(uploadMetadataRefreshTimer);
    uploadMetadataRefreshTimer = undefined;
  }

  function reconcilePendingUploadItemTags() {
    const pending = upload.items.filter((item) => !tagSyncGroupItems.has(item) && !uploadTagReconciliation.isRunning(item));
    for (const group of groupPendingTagSyncs(pending)) {
      if (group.items.length === 1) reconcileUploadItemTags(upload.items.indexOf(group.items[0]));
      else void reconcileTagSyncGroup(group);
    }
  }

  const tagSyncGroupItems = new Set<UploadItem>();

  function reconcileTagSyncGroup({ delta, items }: UploadTagSyncGroup) {
    // Rows may come and go during the requests.
    const forEachItem = (update: (index: number) => void) => {
      const members = new Set(items);
      upload.items.forEach((item, index) => { if (members.has(item)) update(index); });
    };
    for (const item of items) tagSyncGroupItems.add(item);
    const ids = [...new Set(items.flatMap((item) => item.remoteFileID ?? []))];
    return uploadTagReconciliation.run(items, async () => {
      try {
        for (const operation of ['add', 'remove'] as const) {
          const changedTags = delta[operation];
          if (!changedTags.length) continue;
          await new ApiClient($authState.csrfToken).mutateTags(operation, { file_ids: ids, tags: changedTags });
          forEachItem((index) => upload.markItemTagSyncApplied(index, operation, changedTags));
        }
      } catch (error) {
        // One file that is gone fails the whole request, so try them one by one.
        if (!(error instanceof ApiError && error.status === 404)) {
          forEachItem((index) => upload.markItemTagSyncError(index, errorMessage(error)));
        }
      } finally {
        for (const item of items) tagSyncGroupItems.delete(item);
      }
      // Also picks up tags edited in the meantime.
      forEachItem(reconcileUploadItemTags);
      return false;
    });
  }

  function reconcileUploadItemTags(index: number) {
    const item = upload.items[index];
    if (!item?.tagSyncPending || !item.remoteFileID || tagSyncGroupItems.has(item)) return;

    void uploadTagReconciliation.run(item, async () => {
      const currentIndex = upload.items[index] === item ? index : upload.items.indexOf(item);
      if (currentIndex < 0 || !item.tagSyncPending || !item.remoteFileID || item.tagSyncError) return false;

      const delta = upload.itemTagSyncDelta(currentIndex);
      const operation = delta.add.length ? 'add' : delta.remove.length ? 'remove' : null;
      if (!operation) {
        upload.markItemTagSyncApplied(currentIndex, 'add', []);
        return false;
      }

      const changedTags = operation === 'add' ? delta.add : delta.remove;
      const remoteFileID = item.remoteFileID;
      try {
        await new ApiClient($authState.csrfToken).mutateTags(operation, { file_ids: [remoteFileID], tags: changedTags });
        const appliedIndex = upload.items[index] === item ? index : upload.items.indexOf(item);
        if (appliedIndex < 0) return false;
        upload.markItemTagSyncApplied(appliedIndex, operation, changedTags);
        return item.tagSyncPending && Boolean(item.remoteFileID) && !item.tagSyncError;
      } catch (error) {
        const failedIndex = upload.items[index] === item ? index : upload.items.indexOf(item);
        if (failedIndex >= 0) upload.markItemTagSyncError(failedIndex, errorMessage(error));
        return false;
      }
    });
  }

  function setUploadItemTags(index: number, nextTags: string[]) {
    upload.setItemTags(index, nextTags);
    void reconcileUploadItemTags(index);
  }

  function rebaseUploadItemTagsFromRemote(index: number, remoteTags: string[], expectedBaseTags: string[] | undefined) {
    if (!upload.rebaseItemTagsFromRemote(index, remoteTags, expectedBaseTags)) return;
    void reconcileUploadItemTags(index);
  }

  async function submitUpload() {
    if (!upload.files.length) return;
    cancelRequestedJobID = '';
    startUploadMetadataRefresh();
    try {
      const result = await upload.submit((variables) => uploadMutation.mutateAsync(variables), {
        lookUp: lookUpStaged,
        onFound: reconcilePendingUploadItemTags
      });
      reconcilePendingUploadItemTags();
      if (result.changedFiles) beginTrackingUploadResults();
      if (result.queued) void jobsQuery.refetch();
    } finally {
      if (!upload.busy && !upload.activeJobIDs.length) await finishUploadMetadataRefresh();
      uploadMutation.reset();
    }
  }

  async function refreshUploadResults() {
    uploadResultsFloor = Math.max(uploadResultsFloor, liveCurrentQueryCount);
    if (!upload.busy) trackUploadResults = false;
    await refreshUploadQueries(queryClient);
  }

  function selectUploadTarget(value: string) {
    const target = (uploadTargetsQuery.data?.items ?? []).find((candidate) => candidate.id === value);
    upload.setTarget(value, target?.added_at_strategy ?? 'queue', target?.default_tags ?? []);
  }

  function selectUploadFiles(files: FileList | File[] | null) {
    upload.select(files);
    if (upload.autoUpload && files && Array.from(files).length) {
      queueMicrotask(() => void submitUpload());
    }
  }

  // The library may have changed while another page was open.
  $effect(() => {
    if (library.route !== 'upload') return;
    untrack(() => void upload.refreshLibraryMatches(lookUpStaged).catch(() => undefined));
  });

  let urlImportUploadTimer: number | undefined;

  function stageURLImports(imports: URLImport[]) {
    for (const item of imports) heldURLImports.add(item.id);
    upload.selectURLImports(imports);
    if (!upload.autoUpload) return;
    // Links finish one by one. Those that finish together become one upload.
    clearTimeout(urlImportUploadTimer);
    urlImportUploadTimer = window.setTimeout(() => void submitUpload(), 1000);
  }

  // A download is kept for as long as a row needs it: until the row is removed,
  // or its file is in the library.
  $effect(() => {
    const items = upload.items;
    if (!heldURLImports.size) return;
    const needed = new Set(items.map(heldURLImportID));
    releaseHeldURLImports([...heldURLImports].filter((id) => !needed.has(id)));
  });

  function releaseHeldURLImports(ids: string[]) {
    for (const id of ids) heldURLImports.delete(id);
    releaseURLImports($authState.csrfToken, ids);
  }

  function handlePageHide(event: PageTransitionEvent) {
    // A page kept for the Back button still shows its rows when it returns.
    if (event.persisted) return;
    urlDownloads.clear();
    releaseHeldURLImports([...heldURLImports]);
  }

  async function cancelUploadJob(jobID = upload.activeJobID) {
    cancelRequestedJobID = jobID;
    const result = await upload.cancel((id) => cancelJobMutation.mutateAsync(id), jobID);
    if (result.changed) {
      void jobsQuery.refetch();
      if (!upload.busy && !upload.activeJobIDs.length) void finishUploadMetadataRefresh();
    }
  }

  async function cancelJob(job: Job) {
    await cancelJobMutation.mutateAsync(job.id);
  }


  function actionDialogTitle() {
    switch (actionDialog.kind) {
      case 'save-delete': return 'Delete saved search';
      case 'bulk-selected': return 'Tag selected files';
      case 'bulk-remove-selected': return 'Untag selected files';
      case 'bulk-untrack-selected': return 'Untrack selected files';
      case 'bulk-delete-selected': return 'Delete selected files';
      case 'bulk-delete-or-untrack-selected': return 'Delete managed files and untrack external files?';
      case 'untrack-file': return 'Remove from library';
      case 'delete-file': return 'Delete file';
      default: return '';
    }
  }

  function actionDialogDescription() {
    switch (actionDialog.kind) {
      case 'save-delete': return `Delete "${actionDialog.name}" from saved searches.`;
      case 'bulk-selected': return `Add tags to ${selectedCount} selected file${selectedCount === 1 ? '' : 's'}.`;
      case 'bulk-remove-selected': return `Remove tags from ${selectedCount} selected file${selectedCount === 1 ? '' : 's'}.`;
      case 'bulk-untrack-selected': return `Untrack ${selectedCount} selected file${selectedCount === 1 ? '' : 's'} from the library. Files remain on disk.`;
      case 'bulk-delete-selected': return `Permanently delete ${selectedCount} selected file${selectedCount === 1 ? '' : 's'} from disk and remove them from the library. Only files in managed upload targets can be deleted.`;
      case 'bulk-delete-or-untrack-selected': return 'Some selected files are outside configured upload targets. Delete managed files and untrack the external files? External files will remain on disk.';
      case 'untrack-file': return `Untrack \"${actionDialog.name}\" from the library. The file remains on disk.`;
      case 'delete-file': return `Permanently delete \"${actionDialog.name}\" from disk and remove it from the library.`;
      default: return '';
    }
  }

  function actionDialogConfirmText() {
    switch (actionDialog.kind) {
      case 'save-delete': return 'Delete';
      case 'bulk-selected': return 'Add tags';
      case 'bulk-remove-selected': return 'Remove tags';
      case 'bulk-untrack-selected': return 'Untrack';
      case 'bulk-delete-selected': return 'Delete files';
      case 'bulk-delete-or-untrack-selected': return 'Delete and untrack';
      case 'untrack-file': return 'Remove';
      case 'delete-file': return 'Delete file';
      default: return 'Save';
    }
  }

  async function changePassword(currentPassword: string, newPassword: string) {
    await new ApiClient($authState.csrfToken).changePassword(currentPassword, newPassword);
  }

  async function loadNextFilesPage() {
    if (pagedMode || !filesQuery.hasNextPage || filesQuery.isFetchingNextPage) return;
    await filesQuery.fetchNextPage();
  }

  async function loadPreviousFilesPage() {
    if (pagedMode || !filesQuery.hasPreviousPage || filesQuery.isFetchingPreviousPage) return;
    await filesQuery.fetchPreviousPage();
  }

  function selectFilesPage(pageIndex: number) {
    const currentPageIndex = library.page - 1;
    if (!pagedMode || filesQuery.isFetching || pageIndex === currentPageIndex) return;
    library.page = Math.min(Math.max(0, pageIndex), Math.max(0, pagedPageCount - 1)) + 1;
  }

  async function logout() {
    urlDownloads.clear();
    releaseHeldURLImports([...heldURLImports]);
    try {
      await new ApiClient($authState.csrfToken).logout();
    } finally {
      authState.set({ user: null, csrfToken: '', checked: true });
    }
  }
</script>

<svelte:window onkeydown={handleKeydown} onpagehide={handlePageHide} />

{#if $authState.user}
  {@const files = loadedFiles}
  {@const page = fileMetadata}
  <GlobalFileDrop
    onFiles={(files) => {
      library.closePreview();
      setRoute('upload');
      selectUploadFiles(files);
    }}
    onURLs={(urls) => {
      library.closePreview();
      setRoute('upload');
      urlDownloads.add(urls);
    }}
  />
  <AppShell
    username={$authState.user.username}
    route={library.route}
    libraryCount={liveLibraryCount}
    tagCount={tagsQuery.data?.total ?? tagsQuery.data?.tags.length ?? 0}
    jobsActiveCount={jobsQuery.data?.active_count ?? activeJobs.length}
    jobs={(jobsQuery.data?.items ?? []).slice(0, 20)}
    jobsTotalCount={jobsQuery.data?.total_count ?? (jobsQuery.data?.items.length ?? 0)}
    jobsDrawerOpen={jobsDrawerOpen}
    kindCounts={kindFacetsQuery.data?.facets?.kind ?? tagsQuery.data?.facets?.kind ?? page?.facets?.kind ?? []}
    resultKindCounts={sidebarKindCounts}
    libraryKindCounts={tagsQuery.data?.facets?.kind ?? []}
    savedSearches={savedSearchesQuery.data?.items ?? []}
    suggestions={suggestionsQuery.data?.items ?? []}
    metaTags={suggestionsQuery.data?.meta_tags ?? []}
    tags={tagsQuery.data?.tags ?? []}
    search={$searchDraft}
    onRoute={setRoute}
    onSavedSearch={library.runSavedSearch}
    onCreateSavedSearch={createSavedSearch}
    onEditSavedSearch={editSavedSearch}
    onDeleteSavedSearch={deleteSavedSearch}
    onSearchDraft={library.setSearchDraft}
    onSearchCommit={library.commitSearch}
    onJobs={toggleJobsDrawer}
    onCloseJobs={closeJobsDrawer}
    onCancelJob={cancelJob}
  >
    {#if library.route === 'upload'}
      <UploadPanel
        uploadItems={upload.items}
        uploadTags={upload.tags}
        uploadBusy={upload.busy}
        {checkingFiles}
        cancelBusy={upload.cancelBusy}
        cancelRequested={Boolean(cancelRequestedJobID)}
        uploadStatus={upload.status}
        activeUploadJobID={upload.activeJobID}
        targets={uploadTargetsQuery.data?.items ?? []}
        targetID={upload.targetID}
        addedAtStrategy={upload.addedAtStrategy}
        autoUpload={upload.autoUpload}
        tags={tagsQuery.data?.tags ?? []}
        stagedTagCandidates={upload.stagedTagCandidates}
        onTargetInput={selectUploadTarget}
        onFiles={selectUploadFiles}
        urlDownloads={urlDownloads.items}
        onURLs={urlDownloads.add}
        onURLRemove={urlDownloads.remove}
        onURLRetry={urlDownloads.retry}
        onTagsInput={(value) => (upload.tags = value)}
        onItemTagsInput={setUploadItemTags}
        onItemRemoteTagsLoaded={rebaseUploadItemTagsFromRemote}
        onViewerUntrack={untrackPreview}
        onViewerDelete={deletePreview}
        onViewerTagSearch={library.runTagSearch}
        onAddedAtStrategyInput={(value) => (upload.addedAtStrategy = value)}
        onAutoUploadInput={(value) => (upload.autoUpload = value)}
        onSubmit={submitUpload}
        onCancel={cancelUploadJob}
        onClear={upload.clear}
        onRemove={upload.removeAt}
        onRemoveDuplicates={upload.removeStagedDuplicates}
      />
    {:else if library.route === 'jobs'}
      <JobsView jobs={jobsQuery.data?.items ?? []} {authScope} onCancel={cancelJob} />
    {:else if library.route === 'settings'}
      <SettingsView username={$authState.user.username} onLogout={logout} onChangePassword={changePassword} />
    {:else if library.route === 'tags'}
      <TagsView
        libraryCount={liveLibraryCount}
        onTag={library.runTagSearch}
        onNamespace={(namespace) => library.runTagSearch(`${namespace}:`)}
      />
    {:else if library.route === 'shortcuts'}
      <ShortcutsView />
    {:else}
      <MediaGrid
        sessionActive={Boolean($authState.user)}
        isLoading={filesQuery.isLoading}
        isError={filesQuery.isError}
        error={filesQuery.error}
        {files}
        retainedStartIndex={retainedStartIndex}
        totalCount={gridSnapshotTotalCount}
        displayTotalCount={liveCurrentQueryCount}
        libraryCount={liveLibraryCount}
        searchActive={Boolean($submittedSearch)}
        selectedCount={selectedCount}
        {bulkDownloadBusy}
        {bulkDownloadError}
        isSelected={library.isSelected}
        hasNextPage={Boolean(filesQuery.hasNextPage)}
        isFetchingNextPage={Boolean(filesQuery.isFetchingNextPage)}
        hasPreviousPage={Boolean(filesQuery.hasPreviousPage)}
        isFetchingPreviousPage={Boolean(filesQuery.isFetchingPreviousPage)}
        {pagedMode}
        deferPreviousLoad={Boolean(library.pendingPreviewID && !pagedMode && library.transportPage > 1)}
        pageNumber={library.page}
        pageCount={pagedPageCount}
        bind:loadMoreSentinel
        onOpen={(file, files) => library.openPreview(file, files, pagedMode ? (library.page - 1) * $runtimeConfig.itemsPerPage : retainedStartIndex, $runtimeConfig.itemsPerPage)}
        onFindSimilar={(file) => library.runTagSearch(similarTo(file.id))}
        onToggleSelect={library.toggleSelect}
        onExtendSelection={library.extendSelection}
        onSelectAll={selectAllFiles}
        onClearSelection={library.clearSelection}
        onBulkDownload={bulkDownloadSelected}
        onBulkTag={bulkTagSelected}
        onBulkUntag={bulkUntagSelected}
        onSelectionSimilar={similarToSelection ? () => library.runTagSearch(similarToSelection) : undefined}
        onBulkUntrack={bulkUntrackSelected}
        onBulkDelete={bulkDeleteSelected}
        onLoadMore={loadNextFilesPage}
        onLoadPrevious={loadPreviousFilesPage}
        onPage={selectFilesPage}
      >
        {#snippet actions()}
          <div class="library-head-actions">
            {#if newUploadResultCount > 0}
              <button class="g-btn g-btn-sm" type="button" data-testid="refresh-upload-results" onclick={() => void refreshUploadResults()}>
                {newUploadResultCount.toLocaleString()} new item{newUploadResultCount === 1 ? '' : 's'} · Refresh results
              </button>
            {/if}
            {#if smartSearchOn && !selectedCount && canFindSimilarToSearch(library.filterQuery())}
              <button class="g-btn g-btn-sm" type="button" title="Find other files that look like these results" onclick={() => library.runTagSearch(similarToSearch(library.filterQuery()))}><Icon name="similar" size={14} /> Find similar</button>
            {/if}
            {#if ranked}
              <span class="library-order">{ranked === 'best' ? 'Best matches first' : 'Least similar first'}</span>
            {:else}
              <div class="seg" aria-label="Sort field">
                {#each fileSortOptions as option}
                  <button
                    class:active={library.sort === option.value}
                    type="button"
                    onclick={() => (library.sort = option.value)}
                  >
                    {option.label}
                  </button>
                {/each}
              </div>
              <button class="g-btn g-btn-sm" type="button" title="Sort direction" onclick={() => (library.order = library.order === 'desc' ? 'asc' : 'desc')}>
                <Icon name="sort" size={14} /> {sortOrderLabel(library.sort, library.order)}
              </button>
            {/if}
            <GridViewMenu />
          </div>
        {/snippet}
      </MediaGrid>
    {/if}
  </AppShell>

  {#if bulkDownloadURL}
    <iframe title="Bulk download" src={bulkDownloadURL} aria-hidden="true" tabindex="-1" style="display: none"></iframe>
  {/if}

  {#if library.activeFile}
    <PreviewDialog
      file={library.activeFile}
      preloadPrev={library.preloadPrev}
      preloadNext={library.preloadNext}
      preloadAhead={library.preloadAhead}
      moveDirection={library.moveDirection}
      navigationError={library.navigationError}
      tagDraft={tagWorkflow.drafts[library.activeFile.id] ?? ''}
      tagBusy={Boolean(tagWorkflow.busy[library.activeFile.id])}
      tagError={tagWorkflow.errors[library.activeFile.id] ?? ''}
      tags={[]}
      onClose={library.closePreview}
      onPrev={() => library.movePreview(-1)}
      onNext={() => library.movePreview(1)}
      onNestedNavigationChange={(active) => (nestedPreviewNavigation = active)}
      onTagInput={tagWorkflow.updateDraft}
      onMutateTags={(file, operation, value) => value == null
        ? tagWorkflow.mutateFile(file, operation, (variables) => tagMutation.mutateAsync(variables))
        : tagWorkflow.mutateFileTags(file, operation, value, (variables) => tagMutation.mutateAsync(variables))}
      onRemoveTag={(file, tag) => tagWorkflow.removeTag(file, tag, (variables) => tagMutation.mutateAsync(variables))}
      onTagSearch={library.runTagSearch}
      onUntrack={untrackPreview}
      onDelete={deletePreview}
      onContentReplaced={library.updatePreview}
    />
  {/if}

  {#if fileTagDialog.file}
    {@const file = fileTagDialog.file}
    <FileTagDialog
      {file}
      tagCandidates={tagsQuery.data?.tags ?? []}
      initialMode={fileTagDialog.mode}
      draft={tagWorkflow.drafts[file.id] ?? ''}
      busy={Boolean(tagWorkflow.busy[file.id])}
      error={tagWorkflow.errors[file.id] ?? ''}
      onInput={(value) => tagWorkflow.updateDraft(file.id, value)}
      onMutate={(operation, tags) => tagWorkflow.mutateFileTags(file, operation, tags, (variables) => tagMutation.mutateAsync(variables))}
      onRemoveTag={(tag) => tagWorkflow.removeTag(file, tag, (variables) => tagMutation.mutateAsync(variables))}
      onClose={closeFileTagDialog}
    />
  {/if}

  {#if savedSearchDialog}
    {@const saved = savedSearchDialog.saved}
    <SavedSearchDialog
      {saved}
      {authScope}
      current={{ query: library.filterQuery(), sort: library.sort, order: library.order }}
      others={(savedSearchesQuery.data?.items ?? []).filter((item) => item.id !== saved?.id)}
      onSave={(body) => saveSavedSearch(saved?.id, body)}
      onClose={closeSavedSearchDialog}
    />
  {/if}

  {#if actionDialog.kind !== 'none'}
    <ActionDialog
      title={actionDialogTitle()}
      description={actionDialogDescription()}
      label="Tags"
      value={actionDialog.value}
      confirmText={actionDialogConfirmText()}
      destructive={actionDialog.kind === 'save-delete' || actionDialog.kind === 'bulk-untrack-selected' || actionDialog.kind === 'bulk-delete-selected' || actionDialog.kind === 'bulk-delete-or-untrack-selected' || actionDialog.kind === 'untrack-file' || actionDialog.kind === 'delete-file'}
      busy={actionDialog.busy}
      error={actionDialog.error}
      input={actionDialog.kind !== 'save-delete' && actionDialog.kind !== 'bulk-untrack-selected' && actionDialog.kind !== 'bulk-delete-selected' && actionDialog.kind !== 'bulk-delete-or-untrack-selected' && actionDialog.kind !== 'untrack-file' && actionDialog.kind !== 'delete-file'}
      tagInput={isBulkTagDialog()}
      tagCandidates={tagsQuery.data?.tags ?? []}
      onInput={(value) => (actionDialog = { ...actionDialog, value, error: '' })}
      onCancel={closeActionDialog}
      onConfirm={submitActionDialog}
    />
  {/if}
{/if}