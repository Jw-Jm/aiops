import {it,expect,vi} from 'vitest';
import {render,screen,waitFor} from '@testing-library/react';
import {MemoryRouter} from 'react-router-dom';
import {QueryClient,QueryClientProvider} from '@tanstack/react-query';
import {AuditPage} from '../src/pages/admin/AuditPage';
const api=vi.hoisted(()=>({list:vi.fn(),detail:vi.fn()}));
vi.mock('../src/auth/AuthProvider',()=>({useAuth:()=>({session:{subject:'reader'}})}));
vi.mock('../src/api/generated/platform',()=>({getAuditRecords:api.list,getAuditRecord:api.detail}));
it('hides an audit detail returned for another incident',async()=>{
 const reply=(data:unknown)=>Promise.resolve({status:200,data:{data}});
 api.list.mockImplementation(()=>reply([]));api.detail.mockImplementation(()=>reply({auditId:'record',incidentId:'other',eventType:'SECRET_EVENT',record:{reason:'other incident secret'}}));
 render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}><MemoryRouter initialEntries={['/incident?auditId=record']}><AuditPage embedded incidentId="incident" scopeKey="scope"/></MemoryRouter></QueryClientProvider>);
 await waitFor(()=>expect(screen.getAllByRole('alert').length).toBeGreaterThan(1));
 expect(screen.queryByText('SECRET_EVENT')).not.toBeInTheDocument();expect(screen.queryByText('other incident secret')).not.toBeInTheDocument();
});
