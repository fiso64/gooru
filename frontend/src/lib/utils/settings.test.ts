import { describe, expect, it } from 'vitest';
import { bytesToMebibytes, choiceLabel, configValue, mebibytesToBytes, parseInteger, readableSetting, sameFolders, uploadFolderID } from './settings';

describe('settings values', () => {
  it('labels choices', () => {
    expect(choiceLabel('fit_window')).toBe('Fit window');
    expect(choiceLabel('booru-dark')).toBe('Booru dark');
    expect(choiceLabel('prefer_ui')).toBe('Prefer UI');
  });

  it('converts sizes without turning bad input into no limit', () => {
    expect(mebibytesToBytes('1.5')).toBe(1572864);
    expect(bytesToMebibytes(1572864)).toBe('1.5');
    expect(mebibytesToBytes('')).toBeNull();
    expect(mebibytesToBytes('lots')).toBeNull();
    expect(parseInteger('12.5')).toBeNull();
  });

  it('describes values in one line', () => {
    expect(readableSetting({ type: 'bytes' }, 0)).toBe('No limit');
    expect(readableSetting({ type: 'ints', unit: 'px' }, [256, 512])).toBe('256, 512 px');
    expect(readableSetting({ type: 'tags' }, [])).toBe('None');
    expect(readableSetting({ type: 'bool' }, false)).toBe('Off');
  });

  it('keeps config file spelling', () => {
    expect(configValue({ type: 'choice' }, 'prefer_ui')).toBe('prefer_ui');
    expect(configValue({ type: 'bool' }, false)).toBe('false');
    expect(configValue({ type: 'string' }, '')).toBe('not set');
  });

  it('makes unused folder IDs', () => {
    expect(uploadFolderID('Été Photos!', [])).toBe('ete-photos');
    expect(uploadFolderID('Inbox', ['inbox', 'inbox-2'])).toBe('inbox-3');
    expect(uploadFolderID('写真', [])).toBe('folder');
  });
});

describe('sameFolders', () => {
  const folder = { id: 'main', name: 'Main', path: '/srv/main', added_at_strategy: 'queue', default_tags: null };
  it('compares only which folders there are', () => {
    expect(sameFolders([folder], [{ ...folder, name: 'Inbox', default_tags: ['new'] }])).toBe(true);
    expect(sameFolders([folder], [{ ...folder, path: '/srv/other' }])).toBe(false);
    expect(sameFolders([folder], [])).toBe(false);
  });
});
