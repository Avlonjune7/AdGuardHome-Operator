import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import api from '../../api/Api';
import Card from '../ui/Card';
import PageTitle from '../ui/PageTitle';

const groups = ['added', 'changed', 'removed', 'skipped', 'conflicts'] as const;
type Preview = { token: string } & Record<(typeof groups)[number], string[] | null>;

const Migration = () => {
    const { t } = useTranslation();
    const [preview, setPreview] = useState<Preview>();
    const [file, setFile] = useState<File>();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [done, setDone] = useState(false);

    const run = async (action: 'export' | 'preview' | 'apply') => {
        setBusy(true);
        setDone(false);
        setError('');
        try {
            if (action === 'export') {
                const data = await api.makeRequest('migration/export');
                if (!data?.sha256) throw new Error(t('migration_invalid'));
                const url = URL.createObjectURL(new Blob([JSON.stringify(data)], { type: 'application/json' }));
                const link = document.createElement('a');
                link.href = url;
                link.download = 'adguard-business.json';
                link.click();
                window.setTimeout(() => URL.revokeObjectURL(url), 1000);
            } else if (action === 'preview') {
                setPreview(undefined);
                if (!file?.size || file.size > 16 * 1024 * 1024) throw new Error(t('migration_invalid'));
                const data = await file.text();
                const result = await api.makeRequest('migration/preview', 'POST', { data });
                if (!result?.token && !result?.conflicts?.length) throw new Error(t('migration_invalid'));
                setPreview(result);
            } else if (preview) {
                const result = await api.makeRequest('migration/apply', 'POST', { data: { token: preview.token } });
                if (result === '') setDone(true);
                setPreview(undefined);
            }
        } catch (e) {
            setError(e instanceof Error ? e.message : String(e));
            if (action !== 'export') setPreview(undefined);
        } finally {
            setBusy(false);
        }
    };

    return (
        <div>
            <PageTitle title={t('migration_title')} />
            {window.location.protocol === 'http:' && <div className="alert alert-warning">{t('migration_http')}</div>}
            <Card title={t('migration_export')}>
                <p>{t('migration_export_desc')}</p>
                <button className="btn btn-outline-primary" type="button" disabled={busy} onClick={() => run('export')}>
                    {t('migration_export')}
                </button>
            </Card>
            <Card title={t('migration_import')}>
                <p id="migration-help">{t('migration_import_desc')}</p>
                <input
                    className="d-block mb-3 mw-100"
                    type="file"
                    accept=".json,application/json"
                    aria-label={t('migration_import')}
                    aria-describedby="migration-help"
                    disabled={busy}
                    onChange={(e) => {
                        setPreview(undefined);
                        setError('');
                        setDone(false);
                        setFile(e.target.files?.[0]);
                    }}
                />
                <button
                    className="btn btn-primary"
                    type="button"
                    disabled={busy || !file}
                    onClick={() => run('preview')}>
                    {t('migration_preview')}
                </button>
                {preview && (
                    <div className="mt-4">
                        {groups.map((key) => (
                            <details key={key} open={key === 'removed' || key === 'conflicts'}>
                                <summary>
                                    {t(`migration_${key}`)} ({preview[key]?.length || 0})
                                </summary>
                                <ul style={{ overflowWrap: 'anywhere', maxHeight: '16rem', overflowY: 'auto' }}>
                                    {preview[key]?.map((label) => <li key={label}>{label}</li>)}
                                </ul>
                            </details>
                        ))}
                        {preview.token &&
                            (preview.added?.length || preview.changed?.length || preview.removed?.length ? (
                                <>
                                    <p className="mt-3">{t('migration_warn')}</p>
                                    <button
                                        className="btn btn-danger"
                                        type="button"
                                        disabled={busy}
                                        onClick={() => run('apply')}>
                                        {t('migration_apply')}
                                    </button>
                                </>
                            ) : (
                                <p role="status">{t('migration_no_change')}</p>
                            ))}
                    </div>
                )}
                {busy && <p role="status">{t('migration_busy')}</p>}
                {error && (
                    <p role="alert" className="text-danger mt-3">
                        {error}
                    </p>
                )}
                {done && (
                    <p role="status" className="text-success mt-3">
                        {t('migration_done')}
                    </p>
                )}
            </Card>
        </div>
    );
};

export default Migration;
