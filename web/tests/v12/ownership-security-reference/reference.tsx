import ReactDOM from 'react-dom/client';
import { ConfigProvider, App } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { PageVisualReferenceShell, referenceTheme } from '../page-visual-reference/Shell';
import { OwnershipReferenceCatalog } from './catalog';
import { OwnershipReferenceLayers } from './layers';
const state=new URLSearchParams(location.search).get('state')!;
ReactDOM.createRoot(document.getElementById('root')!).render(<ConfigProvider locale={zhCN} theme={{token:referenceTheme}}><App><PageVisualReferenceShell route="/resources"><OwnershipReferenceCatalog/></PageVisualReferenceShell><OwnershipReferenceLayers state={state}/></App></ConfigProvider>);
