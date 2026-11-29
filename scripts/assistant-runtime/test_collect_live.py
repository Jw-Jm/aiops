import importlib.util
from pathlib import Path
import unittest

spec=importlib.util.spec_from_file_location('collector',Path(__file__).with_name('collect_live.py'))
collector=importlib.util.module_from_spec(spec);spec.loader.exec_module(collector)

class CollectionTest(unittest.TestCase):
    def test_cadvisor_maps_only_current_selected_pod_and_container(self):
        pod={'metadata':{'uid':'actual-uid'},'spec':{'containers':[{'name':'app'}]}}
        data='\n'.join([
            'container_cpu_usage_seconds_total{namespace="owned",pod="a",container="app",cpu="total"} 12.5 1700000000000',
            'container_cpu_usage_seconds_total{namespace="other",pod="a",container="app",cpu="total"} 900 1700000000000',
            'container_cpu_usage_seconds_total{namespace="owned",pod="a",container="POD",cpu="total"} 800 1700000000000',
            'container_cpu_usage_seconds_total{namespace="owned",pod="a",container="app",cpu="cpu00"} 700 1700000000000',
            'container_memory_working_set_bytes{namespace="owned",pod="a",container="app"} 4096 1700000000000'])
        result=collector.cadvisor(data,{('owned','a'):pod})
        self.assertEqual(len(result),2)
        self.assertEqual(result[0][1:],('actual-uid','owned','app',12.5,1700000000000))
        self.assertEqual(result[1][4],4096)
    def test_log_transport_messages_are_not_evidence_or_timestamps(self):
        from datetime import datetime, timezone
        now=datetime(2026,11,27,5,0,tzinfo=timezone.utc)
        self.assertIsNone(collector.log_record('unable to retrieve container logs', {}, now))
        self.assertIsNone(collector.log_record('2026-11-27T05:00:01Z future', {}, now))
        self.assertIsNone(collector.log_record('2026-11-27T05:00:00 naive', {}, now))
        row=collector.log_record('2026-11-27T04:59:59Z {"level":"error","exitCode":17}', {'uid':'actual'}, now)
        self.assertEqual(row['level'],'error')
        self.assertEqual(row['uid'],'actual')

    def test_sink_cannot_be_changed_to_external_endpoint(self):
        with self.assertRaises(ValueError):collector.send('https://outside.example','/write','','text/plain')

if __name__=='__main__':unittest.main()
