import React from 'react';
import ReactDOM from 'react-dom';
import { act, Simulate } from 'react-dom/test-utils';
import { afterEach, expect, it, vi } from 'vitest';

import api, { type OperatorOverride } from '../api/Api';
import { OperatorOverrides } from '../components/Filters/Rewrites/OperatorOverrides';
import '../i18n';

let container: HTMLDivElement;

afterEach(() => {
    ReactDOM.unmountComponentAtNode(container);
    container.remove();
    vi.restoreAllMocks();
});

const change = (id: string, value: string) => act(() => {
    const field = container.querySelector<HTMLInputElement>(`#${id}`)!;
    field.value = value;
    Simulate.change(field);
});

const submit = (id: string) => act(async () => {
    Simulate.submit(container.querySelector(`#${id}`)!.closest('form')!);
});

it('queries both lines and adds, edits and removes a single IP override', async () => {
    const ip = '2408:8000::1';
    const ipParam = encodeURIComponent(ip);
    let rule: OperatorOverride | undefined;
    const request = vi.spyOn(api, 'makeRequest').mockImplementation(async (path, method, config) => {
        if (method === 'PUT') {
            rule = config.data;
        } else if (method === 'DELETE') {
            rule = undefined;
        } else if (path === 'rewrite/operator/overrides') {
            return rule ? [rule] : [];
        } else {
            return { ip, automatic: 'chinanet', effective: rule?.operator ?? 'chinanet', overridden: !!rule };
        }
        return '';
    });
    vi.spyOn(window, 'confirm').mockReturnValue(true);
    container = document.createElement('div');
    document.body.appendChild(container);
    await act(async () => {
        ReactDOM.render(<OperatorOverrides />, container);
    });

    expect(container.textContent).toContain('暂无手动规则');
    change('operator-lookup-ip', ip);
    await submit('operator-lookup-ip');
    expect(request).toHaveBeenCalledWith(`rewrite/operator/lookup?ip=${ipParam}`, 'GET');
    expect(container.textContent).toContain('自动识别：中国电信');
    expect(container.textContent).toContain('实际选线：中国电信');

    change('operator-override-ip', ip);
    await submit('operator-override-ip');
    expect(request).toHaveBeenCalledWith('rewrite/operator/overrides/update', 'PUT', { data: { ip, operator: '' } });
    expect(container.querySelector('tbody')?.textContent).toContain('强制默认');
    expect(container.textContent).toContain('自动识别：中国电信');
    expect(container.textContent).toContain('实际选线：默认（单 IP 手动规则）');

    act(() => container.querySelector<HTMLButtonElement>(`[aria-label="编辑 ${ip}"]`)!.click());
    expect(container.querySelector<HTMLInputElement>('#operator-override-ip')?.readOnly).toBe(true);
    change('operator-override-line', 'overseas');
    await submit('operator-override-ip');
    expect(container.querySelector('tbody')?.textContent).toContain('海外');
    expect(container.textContent).toContain('实际选线：海外（单 IP 手动规则）');

    await act(async () => container.querySelector<HTMLButtonElement>(`[aria-label="删除 ${ip}"]`)!.click());
    expect(request).toHaveBeenCalledWith(`rewrite/operator/overrides/delete?ip=${ipParam}`, 'DELETE');
    expect(container.textContent).toContain('暂无手动规则');
    expect(container.textContent).toContain('实际选线：中国电信');
});
