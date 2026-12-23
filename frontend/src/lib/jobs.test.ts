import { describe, expect, it } from 'vitest';
import type { Job } from '$lib/api/types';
import { jobAffectedCount, jobFailedCount, jobProgressPercent, workLabel } from '$lib/jobs';

function job(overrides: Partial<Job>): Job {
  return {
    id: 'operation-1',
    type: 'files.delete',
    status: 'completed',
    submitted_at: '2026-09-13T00:00:00Z',
    ...overrides
  };
}

describe('jobAffectedCount', () => {
  it('prefers the server-owned semantic count', () => {
    expect(jobAffectedCount(job({ affected_count: 5, result: { affected_count: 15 } }))).toBe(5);
  });

  it('uses the completed structured result as a backward-compatible fallback', () => {
    expect(jobAffectedCount(job({ progress_total: 1, result: { affected_count: 17 } }))).toBe(17);
  });

  it('derives completed upload counts from imported file results for legacy payloads', () => {
    expect(
      jobAffectedCount(
        job({
          type: 'upload_import',
          result: {
            affected_count: 0,
            files: [
              { name: 'one.jpg', status: 'imported' },
              { name: 'two.jpg', status: 'duplicate_existing' },
              { name: 'three.jpg', status: 'imported' }
            ]
          }
        })
      )
    ).toBe(2);
  });

  it('keeps running upload progress authoritative over partial results', () => {
    expect(
      jobAffectedCount(
        job({
          type: 'upload_import',
          status: 'running',
          stage: 'importing',
          progress_total: 42,
          result: { affected_count: 0, files: [] }
        })
      )
    ).toBe(42);
  });

  it('does not present generic durable task cardinality as files', () => {
    expect(jobAffectedCount(job({ progress_total: 1 }))).toBeUndefined();
  });

  it('retains server-projected upload file progress while importing', () => {
    expect(jobAffectedCount(job({ type: 'upload_import', status: 'running', stage: 'importing', progress_total: 42 }))).toBe(42);
  });

  it('does not treat receiving upload task progress as affected files', () => {
    expect(jobAffectedCount(job({ type: 'upload_import', status: 'running', stage: 'receiving', progress_total: 1 }))).toBeUndefined();
  });
});

describe('jobFailedCount', () => {
  it('returns the explicit API failure count', () => {
    expect(jobFailedCount(job({ failed_count: 3 }))).toBe(3);
  });

  it('does not infer semantic failures from durable task progress', () => {
    expect(jobFailedCount(job({ progress_failed: 3 }))).toBeUndefined();
  });
});


describe('jobProgressPercent', () => {
  it('keeps generic job progress unchanged', () => {
    expect(jobProgressPercent(job({ status: 'running', progress: 0.42 }))).toBe(42);
  });

  it('maps upload receiving progress from the server transport half to 0-100%', () => {
    expect(jobProgressPercent(job({
      type: 'upload_import',
      status: 'running',
      stage: 'receiving',
      progress: 0.25
    }))).toBe(50);
    expect(jobProgressPercent(job({
      type: 'upload_import',
      status: 'running',
      stage: 'receiving',
      progress: 0.5
    }))).toBe(100);
  });

  it('does not jump backward when an upload moves from receiving to importing', () => {
    expect(jobProgressPercent(job({
      type: 'upload_import',
      status: 'running',
      stage: 'importing',
      progress: 0.5
    }))).toBe(100);
    expect(jobProgressPercent(job({
      type: 'upload_import',
      status: 'running',
      stage: 'importing',
      progress: 0.71
    }))).toBe(100);
  });

  it('shows completed upload jobs at 100 even for stale composite progress', () => {
    expect(jobProgressPercent(job({
      type: 'upload_import',
      status: 'completed',
      progress: 0.5
    }))).toBe(100);
  });
});

describe('workLabel', () => {
  it('counts files, including those that failed', () => {
    const work = { stage: 'Indexing', unit: 'files' as const, done: 1199, total: 2620, failed: 1 };
    expect(workLabel(work)).toBe(`Indexing: ${(1200).toLocaleString()} of ${(2620).toLocaleString()} files`);
    expect(jobProgressPercent(job({ status: 'running', work }))).toBe(45);
    expect(workLabel({ ...work, done: 0, total: 1, failed: 0 })).toBe('Indexing: 0 of 1 file');
  });

  it('shows bytes as sizes', () => {
    expect(workLabel({ stage: 'Uploading', unit: 'bytes', done: 0, total: 2048, failed: 0 })).toBe('Uploading: 0 B of 2.0 KB');
  });

  it('shows only the stage while the total is not known', () => {
    const work = { stage: 'Uploading', unit: 'bytes' as const, done: 0, total: 0, failed: 0 };
    expect(workLabel(work)).toBe('Uploading');
    expect(jobProgressPercent(job({ type: 'upload_import', stage: 'receiving', status: 'running', progress: 0.25, work }))).toBe(50);
  });
});
