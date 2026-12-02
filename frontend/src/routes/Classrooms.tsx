import { useQuery } from "@connectrpc/connect-query";
import { Plus } from "lucide-react";
import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { ClassroomForm } from "@/components/ClassroomForm";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Dialog, DialogContent } from "@/components/ui/dialog";
import { ClassroomService } from "@/gen/rcm/v1/classrooms_pb";

export function Classrooms() {
  const { data, error, isPending } = useQuery(ClassroomService.method.listClassrooms, {});
  const [creating, setCreating] = useState(false);
  const navigate = useNavigate();
  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold">Classrooms</h1>
        <Button size="sm" onClick={() => setCreating(true)}>
          <Plus /> New classroom
        </Button>
      </div>
      {isPending && <p className="text-sm text-muted-foreground">Loading...</p>}
      {error && <p className="text-sm text-destructive">{error.message}</p>}
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
        {data?.classrooms.map((c) => (
          <Link key={c.id.toString()} to={`/classrooms/${c.id}`}>
            <Card size="sm" className="transition-colors hover:bg-accent/40">
              <CardHeader>
                <CardTitle>{c.name}</CardTitle>
              </CardHeader>
              <CardContent className="flex gap-2">
                <Badge variant="secondary">{c.hostCount} hosts</Badge>
              </CardContent>
            </Card>
          </Link>
        ))}
      </div>
      {data && data.classrooms.length === 0 && (
        <p className="text-sm text-muted-foreground">No classrooms yet.</p>
      )}
      <Dialog open={creating} onOpenChange={setCreating}>
        <DialogContent>
          {creating && (
            <ClassroomForm
              onDone={(saved) => {
                setCreating(false);
                if (saved) void navigate(`/classrooms/${saved.id}/hosts`);
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}
