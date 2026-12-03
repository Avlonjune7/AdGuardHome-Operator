import React, { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import api, { type OperatorLookup, type OperatorOverride } from '../../../api/Api';
import { operatorLabel, rewriteOperators } from '../../../helpers/rewriteOperators';

export const OperatorOverrides = () => {
    const { t } = useTranslation();
    const [query, setQuery] = useState('');
    const [result, setResult] = useState<OperatorLookup | null>(null);
    const [rules, setRules] = useState<OperatorOverride[]>([]);
    const [ip, setIp] = useState('');
    const [operator, setOperator] = useState('');
    const [editing, setEditing] = useState(false);
    const [pending, setPending] = useState<'lookup' | 'edit' | null>(null);
    const [loading, setLoading] = useState(true);
    const [listError, setListError] = useState('');
    const [lookupError, setLookupError] = useState('');
    const [editError, setEditError] = useState('');
    const operatorSelect = useRef<HTMLSelectElement>(null);
    const busy = pending !== null;

    const loadRules = async () => {
        setLoading(true);
        setListError('');
        try {
            setRules(await api.getOperatorOverrides());
        } catch (error) {
            setListError(String(error));
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        loadRules();
    }, []);

    const lookup = async (address: string) => {
        setLookupError('');
        setResult(null);
        try {
            setResult(await api.lookupOperator(address));
        } catch (error) {
            setLookupError(String(error));
        }
    };

    const submitLookup = async (event: React.FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        setPending('lookup');
        await lookup(query.trim());
        setPending(null);
    };

    const resetEditor = () => {
        setEditing(false);
        setIp('');
        setOperator('');
        setEditError('');
    };

    const startEdit = (rule: OperatorOverride) => {
        setEditing(true);
        setIp(rule.ip);
        setOperator(rule.operator);
        setEditError('');
        operatorSelect.current?.focus();
    };

    const changeRule = async (address: string, remove: boolean) => {
        setPending('edit');
        setEditError('');
        try {
            if (remove) {
                await api.deleteOperatorOverride(address);
            } else {
                await api.setOperatorOverride({ ip: address, operator });
            }
            if (!remove || (editing && ip === address)) {
                resetEditor();
            }
            await Promise.all([loadRules(), result && lookup(result.ip)]);
        } catch (error) {
            setEditError(String(error));
        } finally {
            setPending(null);
        }
    };

    return (
        <div className="border-top mt-3 pt-3">
            <h4>{t('operator_lookup_title')}</h4>
            <form onSubmit={(event) => submitLookup(event)}>
                <label htmlFor="operator-lookup-ip">{t('ip_address')}</label>
                <div className="form-row align-items-center">
                    <div className="col-sm-6 mb-2">
                        <input
                            id="operator-lookup-ip"
                            className="form-control"
                            placeholder="IPv4 / IPv6"
                            value={query}
                            required
                            disabled={busy}
                            onChange={(event) => setQuery(event.target.value)}
                        />
                    </div>
                    <div className="col-sm-auto mb-2">
                        <button type="submit" className="btn btn-outline-primary" disabled={busy || !query.trim()}>
                            {t('operator_lookup_action')}
                        </button>
                    </div>
                </div>
            </form>
            {pending === 'lookup' && <p role="status">{t('loading_table_status')}</p>}
            {lookupError && <p role="alert" className="text-danger">{lookupError}</p>}
            {result && (
                <div role="status" className="mb-2">
                    <strong>{result.ip}</strong>
                    <div>{t('operator_lookup_automatic', { operator: operatorLabel(result.automatic) })}</div>
                    <div>
                        {t('operator_lookup_effective', { operator: operatorLabel(result.effective) })}
                        {result.overridden && `（${t('operator_override_title')}）`}
                    </div>
                </div>
            )}

            <h4 className="mt-3">{t('operator_override_title')}</h4>
            {loading && <p role="status">{t('loading_table_status')}</p>}
            {listError && (
                <div className="mb-2">
                    <p role="alert" className="text-danger">{listError}</p>
                    <button type="button" className="btn btn-outline-primary" disabled={busy} onClick={loadRules}>
                        {t('operator_override_reload')}
                    </button>
                </div>
            )}
            {!loading && !listError && rules.length === 0 && <p>{t('operator_override_empty')}</p>}
            {rules.length > 0 && (
                <div className="table-responsive">
                    <table className="table table-sm">
                        <thead>
                            <tr>
                                <th scope="col">{t('ip_address')}</th>
                                <th scope="col">{t('operator_override_line')}</th>
                                <th scope="col">{t('operator_override_actions')}</th>
                            </tr>
                        </thead>
                        <tbody>
                            {rules.map((rule) => (
                                <tr key={rule.ip}>
                                    <td>{rule.ip}</td>
                                    <td>
                                        {rule.operator ? operatorLabel(rule.operator) : t('operator_override_default')}
                                    </td>
                                    <td className="text-nowrap">
                                        <button
                                            type="button"
                                            className="btn btn-sm btn-outline-primary mr-2"
                                            aria-label={t('operator_override_edit_ip', { ip: rule.ip })}
                                            disabled={busy || loading || !!listError}
                                            onClick={() => startEdit(rule)}>
                                            {t('edit_table_action')}
                                        </button>
                                        <button
                                            type="button"
                                            className="btn btn-sm btn-outline-danger"
                                            aria-label={t('operator_override_delete_ip', { ip: rule.ip })}
                                            disabled={busy || loading || !!listError}
                                            onClick={() => {
                                                if (window.confirm(t('delete_confirm', { key: rule.ip }))) {
                                                    changeRule(rule.ip, true);
                                                }
                                            }}>
                                            {t('delete_table_action')}
                                        </button>
                                    </td>
                                </tr>
                            ))}
                        </tbody>
                    </table>
                </div>
            )}
            <form onSubmit={(event) => {
                event.preventDefault();
                changeRule(ip.trim(), false);
            }}>
                <div className="form-row align-items-end">
                    <div className="col-sm-5 mb-2">
                        <label htmlFor="operator-override-ip">{t('operator_override_ip')}</label>
                        <input
                            id="operator-override-ip"
                            className="form-control"
                            placeholder="IPv4 / IPv6"
                            value={ip}
                            required
                            readOnly={editing}
                            disabled={busy}
                            onChange={(event) => setIp(event.target.value)}
                        />
                    </div>
                    <div className="col-sm-3 mb-2">
                        <label htmlFor="operator-override-line">{t('operator_override_line')}</label>
                        <select
                            ref={operatorSelect}
                            id="operator-override-line"
                            className="custom-select"
                            value={operator}
                            disabled={busy}
                            onChange={(event) => setOperator(event.target.value)}>
                            {rewriteOperators.map(({ value, label }) => (
                                <option key={value} value={value}>
                                    {value ? label : t('operator_override_default')}
                                </option>
                            ))}
                        </select>
                    </div>
                    <div className="col-sm-auto mb-2">
                        <button
                            type="submit"
                            className="btn btn-outline-primary mr-2"
                            disabled={busy || loading || !!listError || !ip.trim()}>
                            {t(editing ? 'save_btn' : 'operator_override_add')}
                        </button>
                        {editing && (
                            <button
                                type="button"
                                className="btn btn-secondary"
                                disabled={busy}
                                onClick={resetEditor}>
                                {t('cancel_btn')}
                            </button>
                        )}
                    </div>
                </div>
            </form>
            {editError && <p role="alert" className="text-danger">{editError}</p>}
        </div>
    );
};
